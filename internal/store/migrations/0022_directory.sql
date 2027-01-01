-- 0022_directory: opt-out for the public finger@/whois@ user directory.

ALTER TABLE users ADD COLUMN directory_visible INTEGER NOT NULL DEFAULT 1;
