package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/chameleon-db/chameleondb/chameleon/internal/admin"
	"github.com/chameleon-db/chameleondb/chameleon/internal/config"
	"github.com/chameleon-db/chameleondb/chameleon/internal/initwizard"
)

var (
	initDBURL     string
	initCompose   bool
	initDetectDB  bool
	initNoExample bool
	initAgents    bool
	initNoInput   bool
)

var initCmd = &cobra.Command{
	Use:   "init [name]",
	Short: "Initialize a new ChameleonDB project",
	Long: `Create a new ChameleonDB project with schema and configuration.

Always creates:
  .chameleon.yml        Main configuration file
  .chameleon/           Admin directory (config, state, journal, backups)
  schemas/              Schema files; example.cham only if schemas/ has none
  CHAMELEON.md          Getting started guide

When asked for (a question with a terminal, or a flag):
  docker-compose.yml    PostgreSQL 16 for local development
  .env.example          DATABASE_URL with a placeholder password
  AGENTS.md             Rules for coding agents (--agents)

init never overwrites a file it did not create. README.md is never touched.
An existing .env.example only gets a block starting with "# chameleon env"
appended, and only if it has no DATABASE_URL. With --agents, an existing
AGENTS.md only gets a block starting with "# chameleon agents" appended, once. A file that already exists is
skipped and the output says so.

chameleon init --agents on a project that is already initialized only adds the
AGENTS.md block; nothing else is touched.

If no name is provided, initializes in current directory.`,
	Example: `  chameleon init myproject
  chameleon init --detect-db
  chameleon init --db-url ******localhost:5432/app --no-example
  chameleon init --compose --no-input`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var workDir string

		// Determine working directory
		if len(args) > 0 {
			projectName := args[0]
			workDir = projectName

			// Check if already initialized
			configPath := filepath.Join(workDir, ".chameleon.yml")
			if _, err := os.Stat(configPath); err == nil {
				if initAgents {
					return addAgentsBlock(workDir)
				}
				return fmt.Errorf("project already initialized at %s\nRun 'chameleon migrate' to manage migrations or delete .chameleon.yml to reinitialize", workDir)
			}

			// Create project directory
			if err := os.MkdirAll(workDir, 0755); err != nil {
				return fmt.Errorf("failed to create project directory: %w", err)
			}
			printInfo("Creating new project in: %s", workDir)
		} else {
			var err error
			workDir, err = os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get current directory: %w", err)
			}

			// Check if already initialized
			configPath := filepath.Join(workDir, ".chameleon.yml")
			if _, err := os.Stat(configPath); err == nil {
				if initAgents {
					return addAgentsBlock(workDir)
				}
				return fmt.Errorf("ChameleonDB already initialized in current directory\nRun 'chameleon migrate' to manage migrations or delete .chameleon.yml to reinitialize")
			}

			printInfo("Initializing ChameleonDB in current directory: %s", workDir)
		}

		choices, err := initwizard.Resolve(
			initwizard.NewPrompter(os.Stdin, os.Stdout),
			initwizard.Flags{DBURL: initDBURL, Compose: initCompose, DetectDB: initDetectDB, NoExample: initNoExample},
			initwizard.Env{Dir: workDir, Getenv: os.Getenv, Interactive: interactiveTerminal(initNoInput), Ping: pingPostgres},
		)
		if err != nil {
			return err
		}

		// Initialize admin structure (.chameleon/)
		printInfo("Creating .chameleon/ structure...")
		factory := admin.NewManagerFactory(workDir)
		if err := factory.Initialize(); err != nil {
			return fmt.Errorf("failed to create admin structure: %w", err)
		}
		printSuccess("Created .chameleon/ directory")

		// Create .chameleon.yml
		printInfo("Creating .chameleon.yml...")
		cfg := config.Defaults()
		cfg.CreatedAt = time.Now()

		// Set paths relative to workDir if it's a new project
		if len(args) > 0 {
			cfg.Schema.Paths = []string{"./schemas"}
			cfg.Schema.MergedOutput = ".chameleon/state/schema.merged.cham"
		}

		loader := factory.CreateConfigLoader()
		if err := loader.Save(cfg); err != nil {
			return fmt.Errorf("failed to create .chameleon.yml: %w", err)
		}
		printSuccess("Created .chameleon.yml")

		// Create schemas directory
		printInfo("Creating schemas/ directory...")
		schemasDir := filepath.Join(workDir, "schemas")
		if err := os.MkdirAll(schemasDir, 0755); err != nil {
			return fmt.Errorf("failed to create schemas directory: %w", err)
		}

		// Create example schema
		if choices.CreateExample && !initwizard.HasSchemaFiles(schemasDir) {
			schemaPath := filepath.Join(schemasDir, "example.cham")
			created, err := initwizard.WriteFileIfAbsent(schemaPath, []byte(exampleSchema(choices.ExactNaming)), 0644)
			if err != nil {
				return fmt.Errorf("failed to create example schema: %w", err)
			}
			if created {
				printSuccess("Created schemas/example.cham")
			}
		} else if choices.CreateExample {
			printWarning("schemas/ already contains a .cham file; example.cham was not created")
		}

		if choices.WriteCompose {
			created, err := initwizard.WriteComposeFile(workDir)
			if err != nil {
				return err
			}
			if created {
				printSuccess("Created %s (PostgreSQL 16)", initwizard.ComposeFileName)
			} else {
				printWarning("A compose file already exists; it was not changed")
			}

			if choices.RunCompose {
				printInfo("Starting PostgreSQL (docker compose up -d)...")
				if err := runDockerComposeUp(workDir); err != nil {
					printWarning("docker compose failed: %v", err)
				} else if err := waitForPostgres(choices.URL, 20); err != nil {
					printWarning("%v", err)
				} else {
					printSuccess("PostgreSQL is accepting connections")
				}
			}
		}
		if choices.URL != "" {
			result, err := initwizard.WriteEnvExample(workDir, choices.URL)
			if err != nil {
				return err
			}
			switch result {
			case initwizard.EnvCreated:
				printSuccess("Created .env.example (placeholder password)")
			case initwizard.EnvAppended:
				printSuccess("Added a \"# chameleon env\" block to the end of .env.example (placeholder password)")
			case initwizard.EnvUnchanged:
				printInfo(".env.example already has a DATABASE_URL; it was not changed")
			}
		}

		// Create CHAMELEON.md without touching an existing guide.
		guidePath := filepath.Join(workDir, "CHAMELEON.md")
		guide := exampleReadme(filepath.Base(workDir))
		created, err := initwizard.WriteFileIfAbsent(guidePath, []byte(guide), 0644)
		if err != nil {
			return fmt.Errorf("failed to create CHAMELEON.md: %w", err)
		}
		if created {
			printSuccess("Created CHAMELEON.md")
		} else {
			printWarning("CHAMELEON.md already exists; it was not changed")
		}

		if initAgents {
			if err := addAgentsBlock(workDir); err != nil {
				return err
			}
		}

		// Print status
		projectName := filepath.Base(workDir)
		fmt.Println()
		printSuccess("Project initialized successfully!")
		fmt.Println()
		fmt.Println("Structure created:")
		fmt.Println("  .chameleon.yml        Configuration (edit this)")
		fmt.Println("  .chameleon/           Admin directory (auto-managed)")
		fmt.Println("    ├── config.yml      Configuration source")
		fmt.Println("    ├── state/          Local state (not versioned)")
		fmt.Println("    ├── journal/        Operation journal (not versioned)")
		fmt.Println("    └── backups/        Reserved, not used yet (not versioned)")
		fmt.Println("  schemas/              Schema files")
		if choices.CreateExample {
			fmt.Println("    └── example.cham    Example schema")
		}
		fmt.Println("  CHAMELEON.md          Getting started guide")
		fmt.Println()

		fmt.Println("Next steps:")
		if len(args) > 0 {
			fmt.Printf("  cd %s\n", projectName)
		}
		if choices.URL != "" {
			fmt.Printf("  export DATABASE_URL=\"%s\"\n", choices.URL)
		} else {
			fmt.Println("  export DATABASE_URL=\"postgresql://user:password@localhost/dbname\"")
		}
		fmt.Println("  chameleon migrate --dry-run")
		fmt.Println("  chameleon migrate --apply")
		fmt.Println()
		for _, note := range choices.Notes {
			printWarning("%s", note)
		}
		if len(choices.Notes) > 0 {
			fmt.Println()
		}
		fmt.Println("About the mode:")
		fmt.Println("  The first 'chameleon migrate --apply' leaves the project in readonly mode,")
		fmt.Println("  which guards against accidental schema changes. You will be asked there")
		fmt.Println("  whether to set a password and switch to standard mode.")
		fmt.Println()
		fmt.Println("Edit schemas/*.cham to define your database schema.")
		fmt.Println("Configuration: .chameleon.yml (version controlled)")
		fmt.Println("State/Journal: .chameleon/ (local, not versioned)")
		fmt.Println()

		return nil
	},
}

func init() {
	initCmd.Flags().StringVar(&initDBURL, "db-url", "", "PostgreSQL connection string to use (printed as an export line; the config keeps ${DATABASE_URL})")
	initCmd.Flags().BoolVar(&initCompose, "compose", false, "write a docker-compose.yml with PostgreSQL 16")
	initCmd.Flags().BoolVar(&initDetectDB, "detect-db", false, "use the first PostgreSQL connection found in the environment, .env files or compose files")
	initCmd.Flags().BoolVar(&initAgents, "agents", false, "add a block for coding agents to AGENTS.md (created if missing, never rewritten)")
	initCmd.Flags().BoolVar(&initNoExample, "no-example", false, "do not create schemas/example.cham")
	initCmd.Flags().BoolVar(&initNoInput, "no-input", false, "never ask questions (also the case without a terminal or with CI set)")
	rootCmd.AddCommand(initCmd)
}

func exampleSchema(exact bool) string {
	strategy := "plural"
	if exact {
		strategy = "exact"
	}
	return `// ChameleonDB Example Schema
// A small blog schema that shows relations. A relation declares the
// foreign key: Post.author uses the author_id field, so the migration
// creates that constraint for you.

naming ` + strategy + `;

entity User {
    id: uuid primary default uuid(),
    email: string unique,
    name: string,
    created_at: timestamp default now(),
    posts: [Post] via author_id,
}

entity Post {
    id: uuid primary default uuid(),
    title: string,
    content: string,
    published: bool,
    author_id: uuid,
    author: User,
    created_at: timestamp default now(),
    comments: [Comment] via post_id on delete cascade,
}

entity Comment {
    id: uuid primary default uuid(),
    content: string,
    post_id: uuid,
    post: Post on delete cascade,
    user_id: uuid,
    user: User,
    created_at: timestamp default now(),
}
`
}

// addAgentsBlock runs `init --agents`: it only adds the block to AGENTS.md.
func addAgentsBlock(workDir string) error {
	result, err := initwizard.WriteAgentsBlock(workDir)
	if err != nil {
		return err
	}
	switch result {
	case initwizard.AgentsCreated:
		printSuccess("Created AGENTS.md with the rules for coding agents")
	case initwizard.AgentsAppended:
		printSuccess("Added a \"# chameleon agents\" block to the end of AGENTS.md")
	case initwizard.AgentsUnchanged:
		printInfo("AGENTS.md already has the block; it was not changed")
	}
	return nil
}

// agentsSection is the part of CHAMELEON.md for coding agents. Every line has
// to be true for the installed version (ADR-0002); init_helpers_test.go checks
// that the commands it names exist.
func agentsSection() string {
	return "## For coding agents\n\nIf you are an AI coding agent working in this project, these rules apply.\n\n" +
		initwizard.AgentsRules + "\n"
}

func exampleReadme(projectName string) string {
	return `# ` + projectName + `

ChameleonDB project initialized with ` + "`chameleon init`" + `. This file is a quick guide; your own README.md is not touched.

## Quick Start

### 1. Set up database connection

` + "```bash" + `
export DATABASE_URL="postgresql://user:password@localhost/dbname"
` + "```" + `

### 2. Validate your schema

` + "```bash" + `
chameleon migrate --check
` + "```" + `

### 3. Preview migration (dry-run)

` + "```bash" + `
chameleon migrate --dry-run
` + "```" + `

### 4. Apply migration to database

` + "```bash" + `
chameleon migrate --apply
` + "```" + `

## Project Structure

` + "```" + `
.
├── .chameleon.yml          Configuration (version controlled)
├── .chameleon/             Admin directory (local, not versioned)
│   ├── config.yml          Source config
│   ├── state/              Current DB state
│   ├── journal/            Operation journal
│   └── backups/            Reserved: ChameleonDB does not create backups yet
├── schemas/                Schema files
│   └── example.cham        Example schema
└── CHAMELEON.md            This file
` + "```" + `

## Configuration

Edit ` + "`.chameleon.yml`" + ` to:
- Review the database connection (PostgreSQL)
- Set connection string or use ` + "`${DATABASE_URL}`" + ` env var
- Set the schema paths (` + "`schema.paths`" + `)

Keys marked "Planned, not implemented" have no effect yet.

## Schema

Define your database schema in ` + "`schemas/*.cham`" + `:

` + "```" + `
entity User {
    id: uuid primary default uuid(),
    email: string unique,
    name: string,
    created_at: timestamp default now(),
    posts: [Post] via author_id,
}

entity Post {
    id: uuid primary default uuid(),
    title: string,
    author_id: uuid,
    author: User,
    created_at: timestamp default now(),
}
` + "```" + `

Run ` + "`chameleon migrate --check`" + ` to validate.

## Migrations

Migrations are tracked in ` + "`.chameleon/state/migrations/manifest.json`" + `.

Each migration:
- Has a unique version (timestamp-based)
- Includes schema hash for integrity
- Only creates what is missing; it never alters existing tables

ChameleonDB does not create backups and has no rollback yet (both are planned).
Take your own backup (` + "`pg_dump`" + `) before applying.

## Mode

The first ` + "`chameleon migrate --apply`" + ` leaves the project in readonly mode, which
guards against accidental schema changes (it is not access control). To change
the schema later: ` + "`chameleon config auth set-password`" + `, then
` + "`chameleon config set mode=standard`" + `.

View history:

` + "```bash" + `
chameleon journal migrations
` + "```" + `

` + agentsSection() + `## Development

### Validate schema

` + "```bash" + `
chameleon migrate --check
` + "```" + `

### View the operation journal

` + "```bash" + `
chameleon journal last 10
` + "```" + `

### See migration history

` + "```bash" + `
chameleon journal migrations
` + "```" + `

## Learn More

- [ChameleonDB Documentation](https://docs.chameleondb.dev)
- [Schema Reference](https://docs.chameleondb.dev/schema/entities)
- [Query API](https://docs.chameleondb.dev/queries/overview)
`
}
