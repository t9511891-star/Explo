-- Track accounts created with temporary passwords. They must change the
-- password before accessing the application or their tenant data.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS must_change_password TINYINT(1) NOT NULL DEFAULT 0
    AFTER enabled;
