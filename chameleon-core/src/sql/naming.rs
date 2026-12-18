//! Storage names derived from schema names (E1-17).
//!
//! This module is the only implementation of the table naming rule. The Go
//! runtime calls it through the FFI (`chameleon_entity_to_table`,
//! `chameleon_table_to_entity`), so migrations, queries, mutations and
//! introspection all agree.
//!
//! # Table naming rule
//!
//! An entity name becomes a table name in two steps.
//!
//! 1. **Words, snake_case.** The name is split into words and joined with `_`,
//!    in lower case. A word boundary is placed before an upper-case letter
//!    when the previous character is a lower-case letter or a digit, or when
//!    the previous character is upper case and the next one is lower case.
//!    So a run of capitals is an acronym, and an acronym followed by a word
//!    splits before the last capital: `HTTPServer` -> `http_server`,
//!    `UUIDKey` -> `uuid_key`, `UserID` -> `user_id`, `OrderItem` ->
//!    `order_item`, `Http2Server` -> `http2_server`. Digits never start a
//!    word. An existing `_` is kept as a boundary and never doubled.
//! 2. **Plural of the last word.** In this order:
//!    - a word in [`IRREGULAR_PLURALS`] takes its listed plural
//!      (`Person` -> `people`, `SalesPerson` -> `sales_people`);
//!    - a word ending in a consonant followed by `y` ends in `ies`
//!      (`Category` -> `categories`; `Key` -> `keys`);
//!    - a word ending in `s` is kept as it is (`News` -> `news`,
//!      `Campus` -> `campus`);
//!    - words ending in x, z, ch or sh take es,
//!    - otherwise `s` is appended (`User` -> `users`).
//!
//! Column names retain their spelling unless explicitly mapped.

/// Irregular plurals, by singular word (lower case, sorted by singular).
///
/// Applied to the last word of a table name only. Plurals are unique, so the
/// reverse lookup used by introspection is unambiguous. Adding or changing an
/// entry renames the table of every entity whose last word matches: treat it
/// as a breaking change.
pub const IRREGULAR_PLURALS: &[(&str, &str)] = &[
    ("access", "accesses"),
    ("address", "addresses"),
    ("alias", "aliases"),
    ("analysis", "analyses"),
    ("axis", "axes"),
    ("basis", "bases"),
    ("batch", "batches"),
    ("box", "boxes"),
    ("branch", "branches"),
    ("bus", "buses"),
    ("business", "businesses"),
    ("buzz", "buzzes"),
    ("calf", "calves"),
    ("child", "children"),
    ("class", "classes"),
    ("crisis", "crises"),
    ("criterion", "criteria"),
    ("curriculum", "curricula"),
    ("datum", "data"),
    ("diagnosis", "diagnoses"),
    ("echo", "echoes"),
    ("equipment", "equipment"),
    ("feedback", "feedback"),
    ("fish", "fish"),
    ("focus", "foci"),
    ("foot", "feet"),
    ("formula", "formulae"),
    ("goose", "geese"),
    ("half", "halves"),
    ("hero", "heroes"),
    ("index", "indices"),
    ("information", "information"),
    ("knife", "knives"),
    ("leaf", "leaves"),
    ("life", "lives"),
    ("loaf", "loaves"),
    ("man", "men"),
    ("match", "matches"),
    ("matrix", "matrices"),
    ("medium", "media"),
    ("metadata", "metadata"),
    ("mouse", "mice"),
    ("nucleus", "nuclei"),
    ("person", "people"),
    ("phenomenon", "phenomena"),
    ("potato", "potatoes"),
    ("process", "processes"),
    ("quiz", "quizzes"),
    ("radius", "radii"),
    ("search", "searches"),
    ("self", "selves"),
    ("series", "series"),
    ("sheep", "sheep"),
    ("species", "species"),
    ("status", "statuses"),
    ("syllabus", "syllabi"),
    ("synopsis", "synopses"),
    ("tax", "taxes"),
    ("thesis", "theses"),
    ("tomato", "tomatoes"),
    ("tooth", "teeth"),
    ("vertex", "vertices"),
    ("wife", "wives"),
    ("woman", "women"),
];

fn plural_of(word: &str) -> Option<&'static str> {
    IRREGULAR_PLURALS
        .binary_search_by(|(singular, _)| (*singular).cmp(word))
        .ok()
        .map(|i| IRREGULAR_PLURALS[i].1)
}

fn singular_of(word: &str) -> Option<&'static str> {
    IRREGULAR_PLURALS
        .iter()
        .find(|(_, plural)| *plural == word)
        .map(|(singular, _)| *singular)
}

fn is_vowel(c: char) -> bool {
    matches!(c.to_ascii_lowercase(), 'a' | 'e' | 'i' | 'o' | 'u')
}

/// Convert an entity name to its table name (see the module documentation
/// for the rule): `User` -> `users`, `OrderItem` -> `order_items`,
/// `Person` -> `people`, `Category` -> `categories`, `HTTPServer` ->
/// `http_servers`.
///
/// Total: never panics and returns a string for any input. Whether the result
/// is a storable identifier is checked separately ([`quote_ident`], and the
/// type checker rejects schemas whose table names are not storable).
pub fn entity_to_table(entity_name: &str) -> String {
    let snake = pascal_to_snake(entity_name);
    let split = snake.rfind('_').map_or(0, |i| i + 1);
    let (prefix, last) = snake.split_at(split);
    format!("{}{}", prefix, pluralize_word(last))
}

/// Best-effort inverse of [`entity_to_table`], used by introspection to
/// suggest an entity name for an existing table: `users` -> `User`,
/// `order_items` -> `OrderItem`, `people` -> `Person`, `categories` ->
/// `Category`.
///
/// The inverse is lossy: acronyms are not recovered (`http_servers` ->
/// `HttpServer`) and a singular table name ending in `s` loses it
/// (`campus` -> `Campu`). Empty segments (`a__b`, a leading `_`) are dropped.
pub fn table_to_entity(table_name: &str) -> String {
    let parts: Vec<&str> = table_name.split('_').filter(|p| !p.is_empty()).collect();
    let mut out = String::new();
    for (i, part) in parts.iter().enumerate() {
        let word = if i + 1 == parts.len() {
            singularize_word(part)
        } else {
            (*part).to_string()
        };
        let mut chars = word.chars();
        if let Some(first) = chars.next() {
            out.extend(first.to_uppercase());
            out.push_str(chars.as_str());
        }
    }
    out
}

/// Convert PascalCase to snake_case (step 1 of the rule).
pub(crate) fn pascal_to_snake(name: &str) -> String {
    let chars: Vec<char> = name.chars().collect();
    let mut result = String::with_capacity(name.len() + 4);

    for (i, &ch) in chars.iter().enumerate() {
        if ch.is_uppercase() && i > 0 {
            let prev = chars[i - 1];
            let next_is_lower = chars.get(i + 1).is_some_and(|c| c.is_lowercase());
            let boundary = prev.is_lowercase()
                || prev.is_ascii_digit()
                || (prev.is_uppercase() && next_is_lower);
            if boundary && !result.ends_with('_') {
                result.push('_');
            }
        }
        result.extend(ch.to_lowercase());
    }

    result
}

/// Plural of one lower-case word (step 2 of the rule).
fn pluralize_word(word: &str) -> String {
    if let Some(plural) = plural_of(word) {
        return plural.to_string();
    }
    if let Some(stem) = word.strip_suffix('y') {
        if stem
            .chars()
            .last()
            .is_some_and(|c| c.is_ascii_alphabetic() && !is_vowel(c))
        {
            return format!("{}ies", stem);
        }
    }
    if word.ends_with('s') {
        return word.to_string();
    }
    if ["x", "z", "ch", "sh"]
        .iter()
        .any(|ending| word.ends_with(ending))
    {
        return format!("{word}es");
    }
    format!("{}s", word)
}

/// Singular of one word, inverse of [`pluralize_word`] where it can be.
/// Dictionary lookups ignore ASCII case; other characters are kept.
fn singularize_word(word: &str) -> String {
    let lower = word.to_ascii_lowercase();
    if let Some(singular) = singular_of(&lower) {
        return singular.to_string();
    }
    // A word that is itself a dictionary singular (`status`, `address`) is
    // already singular.
    if plural_of(&lower).is_some() {
        return word.to_string();
    }
    // `to_ascii_lowercase` keeps byte offsets, so slicing `word` is safe.
    if let Some(stem) = lower.strip_suffix("ies") {
        if stem
            .chars()
            .last()
            .is_some_and(|c| c.is_ascii_alphabetic() && !is_vowel(c))
        {
            return format!("{}y", &word[..stem.len()]);
        }
    }
    if ["xes", "zes", "ches", "shes"]
        .iter()
        .any(|ending| lower.ends_with(ending))
    {
        return word[..word.len() - 2].to_string();
    }
    if lower.len() > 1 && lower.ends_with('s') && !lower.ends_with("ss") {
        return word[..word.len() - 1].to_string();
    }
    word.to_string()
}

/// PostgreSQL's default identifier limit is in bytes.
pub fn is_storable(name: &str) -> bool {
    !name.is_empty() && name.len() <= 63 && !name.contains(['\0', '"'])
}

/// Render one physical identifier. A period is part of its name.
pub fn quote_ident(name: &str) -> Option<String> {
    is_storable(name).then(|| format!("\"{name}\""))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_quote_ident_accepts_plain_names() {
        assert_eq!(quote_ident("users").as_deref(), Some("\"users\""));
        assert_eq!(quote_ident("_a1").as_deref(), Some("\"_a1\""));
        assert_eq!(quote_ident("createdAt").as_deref(), Some("\"createdAt\""));
    }

    #[test]
    fn test_quote_ident_rejects_other_names() {
        for name in ["", "a\"b", "a\0b", &"a".repeat(64), &"é".repeat(32)] {
            assert!(quote_ident(name).is_none());
        }
        for name in [
            "1a", "a b", "a-b", "a.b", "a'b", "a;b", "a--b", "a/*b", "a\\b", "éa", "aé",
        ] {
            assert_eq!(quote_ident(name), Some(format!("\"{name}\"")));
        }
    }

    #[test]
    fn plural_suffixes_round_trip() {
        for (entity, table) in [
            ("Topaz", "topazes"),
            ("Quiz", "quizzes"),
            ("Buzz", "buzzes"),
            ("Wish", "wishes"),
            ("Dish", "dishes"),
            ("Watch", "watches"),
            ("Church", "churches"),
            ("Prefix", "prefixes"),
            ("Suffix", "suffixes"),
            ("MyQuiz", "my_quizzes"),
        ] {
            assert_eq!(entity_to_table(entity), table);
            assert_eq!(table_to_entity(table), entity);
        }
    }

    #[test]
    fn dictionary_is_sorted_lowercase_and_plurals_are_unique() {
        for pair in IRREGULAR_PLURALS.windows(2) {
            assert!(
                pair[0].0 < pair[1].0,
                "not sorted: {:?} >= {:?}",
                pair[0],
                pair[1]
            );
        }
        let mut plurals: Vec<&str> = IRREGULAR_PLURALS.iter().map(|(_, p)| *p).collect();
        plurals.sort_unstable();
        plurals.dedup();
        assert_eq!(plurals.len(), IRREGULAR_PLURALS.len(), "duplicate plural");
        for (singular, plural) in IRREGULAR_PLURALS {
            for w in [singular, plural] {
                assert!(
                    !w.is_empty() && w.chars().all(|c| c.is_ascii_lowercase()),
                    "entry must be a lower-case ASCII word: {:?}",
                    w
                );
            }
        }
    }

    #[test]
    fn table_names_follow_the_rule() {
        let cases = [
            // regular
            ("User", "users"),
            ("Post", "posts"),
            ("OrderItem", "order_items"),
            ("TodoList", "todo_lists"),
            ("user", "users"),
            // dictionary, applied to the last word
            ("Person", "people"),
            ("SalesPerson", "sales_people"),
            ("Child", "children"),
            ("Address", "addresses"),
            ("ShippingAddress", "shipping_addresses"),
            ("Status", "statuses"),
            ("Box", "boxes"),
            ("Sheep", "sheep"),
            ("Metadata", "metadata"),
            ("Datum", "data"),
            // consonant + y
            ("Category", "categories"),
            ("ProductCategory", "product_categories"),
            ("Company", "companies"),
            ("Key", "keys"),
            ("Day", "days"),
            ("Y", "ys"),
            // ends in s, not in the dictionary: kept
            ("News", "news"),
            ("Campus", "campus"),
            ("Settings", "settings"),
            // acronyms
            ("HTTPServer", "http_servers"),
            ("UUIDKey", "uuid_keys"),
            ("UserID", "user_ids"),
            ("APIKey", "api_keys"),
            ("URL", "urls"),
            ("ID", "ids"),
            ("A", "as"),
            ("OAuthToken", "o_auth_tokens"),
            // digits
            ("Http2Server", "http2_servers"),
            ("Item2", "item2s"),
            ("V2Item", "v2_items"),
            // underscores
            ("Order_Item", "order_items"),
            ("order_item", "order_items"),
            ("_Hidden", "_hiddens"),
            ("Foo_", "foo_s"),
            ("", "s"),
        ];
        for (entity, table) in cases {
            assert_eq!(entity_to_table(entity), table, "entity {:?}", entity);
        }
    }

    #[test]
    fn entity_to_table_is_total_on_unusual_input() {
        // Never panics; the type checker decides what is storable.
        for name in ["\u{e9}t\u{e9}", "\u{130}X", "\u{0}", "__", "Ʃy", "aY"] {
            let _ = entity_to_table(name);
            let _ = table_to_entity(name);
        }
    }

    #[test]
    fn table_to_entity_inverts_the_rule_where_it_can() {
        let cases = [
            ("users", "User"),
            ("user_posts", "UserPost"),
            ("order_items", "OrderItem"),
            ("people", "Person"),
            ("user_people", "UserPerson"),
            ("statuses", "Status"),
            ("status", "Status"),
            ("addresses", "Address"),
            ("address", "Address"),
            ("categories", "Category"),
            ("keys", "Key"),
            ("analyses", "Analysis"),
            ("sheep", "Sheep"),
            ("profile", "Profile"),
            ("Users", "User"),
            ("PEOPLE", "Person"),
            ("a__b", "AB"),
            ("_x", "X"),
            ("", ""),
            ("s", "S"),
        ];
        for (table, entity) in cases {
            assert_eq!(table_to_entity(table), entity, "table {:?}", table);
        }
    }

    #[test]
    fn round_trip_for_single_and_compound_words() {
        let mut names: Vec<String> = IRREGULAR_PLURALS
            .iter()
            .map(|(singular, _)| {
                let mut c = singular.chars();
                let first = c.next().unwrap().to_ascii_uppercase();
                format!("{}{}", first, c.as_str())
            })
            .collect();
        names.extend(
            [
                "User",
                "OrderItem",
                "Category",
                "ProductCategory",
                "Key",
                "SalesPerson",
                "TodoList",
            ]
            .iter()
            .map(|s| s.to_string()),
        );
        for name in names {
            assert_eq!(
                table_to_entity(&entity_to_table(&name)),
                name,
                "round trip of {:?}",
                name
            );
        }
    }

    #[test]
    fn test_simple_entity() {
        assert_eq!(entity_to_table("User"), "users");
        assert_eq!(entity_to_table("Order"), "orders");
    }

    #[test]
    fn test_compound_entity() {
        assert_eq!(entity_to_table("OrderItem"), "order_items");
    }
}
