export const databaseBrands = [
  {name: "PostgreSQL", file: "postgresql.png", href: "https://www.postgresql.org/", kind: "symbol"},
  {name: "Supabase", file: "supabase.svg", href: "https://supabase.com/", kind: "symbol"},
  {name: "Neon", file: "neon.svg", href: "https://neon.com/", kind: "symbol"},
  {name: "MongoDB", file: "mongodb.ico", href: "https://www.mongodb.com/", kind: "symbol"},
  {name: "MySQL", file: "mysql.png", href: "https://www.mysql.com/", kind: "badge"},
  {name: "MariaDB", file: "mariadb.svg", href: "https://mariadb.com/", kind: "wordmark"},
  {name: "SQLite", file: "sqlite.svg", href: "https://www.sqlite.org/", kind: "wordmark"},
] as const;

export const databaseLogoPath = (file: typeof databaseBrands[number]["file"]) => "/brand/databases/" + file;
