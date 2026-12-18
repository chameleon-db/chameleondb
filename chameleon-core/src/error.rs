use serde::{Deserialize, Serialize};
use std::fmt;

/// Detailed parse error with position and context
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct ParseErrorDetail {
    /// Human-readable error message
    pub message: String,
    /// Line number (1-indexed)
    pub line: usize,
    /// Column number (1-indexed)
    pub column: usize,
    /// Optional code snippet showing the error location
    pub snippet: Option<String>,
    /// Optional suggestion for fixing the error
    pub suggestion: Option<String>,
    /// The problematic token/text if available
    pub token: Option<String>,
}

impl ParseErrorDetail {
    pub fn new(message: String, line: usize, column: usize) -> Self {
        ParseErrorDetail {
            message,
            line,
            column,
            snippet: None,
            suggestion: None,
            token: None,
        }
    }

    pub fn with_snippet(mut self, snippet: String) -> Self {
        self.snippet = Some(snippet);
        self
    }

    pub fn with_suggestion(mut self, suggestion: String) -> Self {
        self.suggestion = Some(suggestion);
        self
    }

    pub fn with_token(mut self, token: String) -> Self {
        self.token = Some(token);
        self
    }
}

/// Main error type for ChameleonDB
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", content = "data")]
pub enum ChameleonError {
    /// Parse error with detailed position information
    ParseError(ParseErrorDetail),
    /// Validation error (type checking, etc)
    ValidationError { message: String },
    /// Internal error (should not happen in normal use)
    InternalError { message: String },
}

impl fmt::Display for ChameleonError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            ChameleonError::ParseError(detail) => {
                write!(
                    f,
                    "Parse error at line {}, column {}: {}",
                    detail.line, detail.column, detail.message
                )
            }
            ChameleonError::ValidationError { message } => {
                write!(f, "Validation error: {}", message)
            }
            ChameleonError::InternalError { message } => {
                write!(f, "Internal error: {}", message)
            }
        }
    }
}

impl std::error::Error for ChameleonError {}

/// Convert from LALRPOP parse errors
/// The identifier terminal as lalrpop names it in "expected" lists.
const IDENT_TERMINAL: &str = r##"r#"[a-zA-Z_][a-zA-Z0-9_]*"#"##;

/// Type keywords that the grammar also accepts as names (ADR-0016,
/// decision 9).
const CONTEXTUAL_KEYWORDS: &[&str] = &[
    "\"bool\"",
    "\"date\"",
    "\"decimal\"",
    "\"float\"",
    "\"int\"",
    "\"json\"",
    "\"string\"",
    "\"timestamp\"",
    "\"uuid\"",
    "\"vector\"",
];

/// Where a name is expected, the type keywords are names too; listing them
/// next to the identifier pattern adds nothing, so they are dropped. Where a
/// type may follow (after ":" or "["), "[" is expected as well, and the
/// keywords are kept because there they are types.
fn without_redundant_keywords(expected: Vec<String>) -> Vec<String> {
    let mut expected = expected;
    if expected.iter().any(|e| e == IDENT_TERMINAL) {
        expected.retain(|e| {
            !matches!(
                e.trim_matches('"'),
                "naming"
                    | "plural"
                    | "exact"
                    | "references"
                    | "on"
                    | "delete"
                    | "update"
                    | "cascade"
                    | "restrict"
                    | "set"
                    | "null"
                    | "no"
                    | "action"
            )
        });
    }
    let name_position =
        expected.iter().any(|e| e == IDENT_TERMINAL) && !expected.iter().any(|e| e == "\"[\"");
    for token in &mut expected {
        if token == IDENT_TERMINAL {
            *token = "identifier".into();
        } else if token.starts_with("r#") && token.contains(r#"\""#) {
            *token = "quoted string".into();
        }
    }
    if name_position {
        expected.sort_by_key(|e| e != "\"}\"");
    }
    if !name_position {
        return expected;
    }
    expected
        .into_iter()
        .filter(|e| !CONTEXTUAL_KEYWORDS.contains(&e.as_str()))
        .collect()
}

/// An error raised by a grammar action (for example a literal out of range),
/// with the byte offset where the offending token starts.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct GrammarError {
    pub message: &'static str,
    pub location: usize,
}

impl From<lalrpop_util::ParseError<usize, lalrpop_util::lexer::Token<'_>, GrammarError>>
    for ChameleonError
{
    fn from(
        err: lalrpop_util::ParseError<usize, lalrpop_util::lexer::Token, GrammarError>,
    ) -> Self {
        use lalrpop_util::ParseError;

        match err {
            ParseError::InvalidToken { location } => {
                ChameleonError::ParseError(ParseErrorDetail::new(
                    "Invalid token".to_string(),
                    1, // We'll improve this
                    location + 1,
                ))
            }
            ParseError::UnrecognizedEof { location, expected } => {
                let expected = without_redundant_keywords(expected);
                let message = if expected.is_empty() {
                    "Unexpected end of file".to_string()
                } else {
                    format!(
                        "Unexpected end of file, expected one of: {}",
                        expected.join(", ")
                    )
                };
                ChameleonError::ParseError(
                    ParseErrorDetail::new(message, 1, location + 1)
                        .with_suggestion("Check if you're missing a closing brace }".to_string()),
                )
            }
            ParseError::UnrecognizedToken { token, expected } => {
                let expected = without_redundant_keywords(expected);
                let (start, tok, _end) = token;
                let token_str = format!("{:?}", tok.1);

                let message = if expected.is_empty() {
                    format!("Unexpected token: {}", token_str)
                } else {
                    format!(
                        "Unexpected token: {}, expected one of: {}",
                        token_str,
                        expected.join(", ")
                    )
                };

                ChameleonError::ParseError(
                    ParseErrorDetail::new(message, 1, start + 1).with_token(token_str),
                )
            }
            ParseError::ExtraToken { token } => {
                let (start, tok, _end) = token;
                ChameleonError::ParseError(ParseErrorDetail::new(
                    format!("Extra unexpected token: {:?}", tok),
                    1,
                    start + 1,
                ))
            }
            ParseError::User { error } => ChameleonError::ParseError(ParseErrorDetail::new(
                error.message.to_string(),
                1,
                error.location + 1,
            )),
        }
    }
}
