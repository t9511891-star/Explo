#!/bin/bash
# This script is sourced by the MariaDB image on the first initialization only.
# Passwords are generated as hexadecimal strings, so they are safe in this SQL.
set -e

mariadb --protocol=socket -uroot -p"${MARIADB_ROOT_PASSWORD}" <<SQL
CREATE DATABASE IF NOT EXISTS explo_control CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE USER IF NOT EXISTS 'explo_control'@'%' IDENTIFIED BY '${CONTROL_DB_PASSWORD}';
ALTER USER 'explo_control'@'%' IDENTIFIED BY '${CONTROL_DB_PASSWORD}';
GRANT ALL PRIVILEGES ON explo_control.* TO 'explo_control'@'%';

CREATE USER IF NOT EXISTS 'explo_provisioner'@'%' IDENTIFIED BY '${PROVISIONER_DB_PASSWORD}';
ALTER USER 'explo_provisioner'@'%' IDENTIFIED BY '${PROVISIONER_DB_PASSWORD}';

-- The provisioner can create/drop tenant databases and create tenant accounts.
GRANT CREATE, CREATE USER ON *.* TO 'explo_provisioner'@'%';

-- DROP and tenant-scoped grants are limited to Explo tenant and restore-verification
-- schemas. The provisioner cannot drop the control database or unrelated schemas.
GRANT ALL PRIVILEGES ON `explo\_t\_%`.* TO 'explo_provisioner'@'%' WITH GRANT OPTION;
GRANT ALL PRIVILEGES ON `explo\_verify\_%`.* TO 'explo_provisioner'@'%' WITH GRANT OPTION;

FLUSH PRIVILEGES;
SQL
