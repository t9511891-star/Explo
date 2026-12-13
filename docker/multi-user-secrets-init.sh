#!/bin/sh
set -eu

echo '[bootstrap] Preparing persistent directories.'
mkdir -p /secrets /bootstrap

secrets_valid=false
if [ -s /secrets/mariadb.env ] && [ -s /secrets/app.env ] \
  && grep -q '^MARIADB_ROOT_PASSWORD=.' /secrets/mariadb.env \
  && grep -q '^CONTROL_DB_PASSWORD=.' /secrets/mariadb.env \
  && grep -q '^PROVISIONER_DB_PASSWORD=.' /secrets/mariadb.env \
  && grep -q '^CONTROL_DB_PASSWORD=.' /secrets/app.env \
  && grep -q '^PROVISIONER_DB_PASSWORD=.' /secrets/app.env \
  && grep -q '^EXPLO_TENANT_MASTER_KEY=.' /secrets/app.env; then
  secrets_valid=true
fi

if [ "$secrets_valid" = true ]; then
  echo 'Persistent Explo secrets already exist; keeping them unchanged.'
elif [ -e /secrets/mariadb.env ] || [ -e /secrets/app.env ]; then
  echo 'ERROR: persistent secret files are incomplete or contain empty values.' >&2
  echo 'Do not remove them unless the database is confirmed uninitialized.' >&2
  exit 1
else
  echo '[bootstrap] Generating persistent credentials.'
  umask 077
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > /secrets/root_password.tmp
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > /secrets/control_password.tmp
  od -An -N32 -tx1 /dev/urandom | tr -d ' \n' > /secrets/provisioner_password.tmp
  head -c 32 /dev/urandom | base64 | tr -d '\n' > /secrets/master_key.tmp

  {
    printf 'MARIADB_ROOT_PASSWORD='
    cat /secrets/root_password.tmp
    printf '\nCONTROL_DB_PASSWORD='
    cat /secrets/control_password.tmp
    printf '\nPROVISIONER_DB_PASSWORD='
    cat /secrets/provisioner_password.tmp
    printf '\n'
  } > /secrets/mariadb.env.tmp
  {
    printf 'CONTROL_DB_PASSWORD='
    cat /secrets/control_password.tmp
    printf '\nPROVISIONER_DB_PASSWORD='
    cat /secrets/provisioner_password.tmp
    printf '\nEXPLO_TENANT_MASTER_KEY='
    cat /secrets/master_key.tmp
    printf '\n'
  } > /secrets/app.env.tmp
  chmod 600 /secrets/mariadb.env.tmp /secrets/app.env.tmp
  mv /secrets/mariadb.env.tmp /secrets/mariadb.env
  mv /secrets/app.env.tmp /secrets/app.env
  rm -f /secrets/root_password.tmp /secrets/control_password.tmp /secrets/provisioner_password.tmp /secrets/master_key.tmp
  echo 'Generated and persisted fresh Explo multi-user credentials.'
fi

echo '[bootstrap] Writing MariaDB initialization script.'
cat > /bootstrap/10-explo-multi-user.sh <<'INIT_SCRIPT'
#!/bin/bash
set -euo pipefail

mariadb --protocol=socket -uroot --password="$MARIADB_ROOT_PASSWORD" <<SQL
CREATE DATABASE IF NOT EXISTS explo_control CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;

CREATE USER IF NOT EXISTS 'explo_control'@'%' IDENTIFIED BY '$CONTROL_DB_PASSWORD';
ALTER USER 'explo_control'@'%' IDENTIFIED BY '$CONTROL_DB_PASSWORD';
GRANT ALL PRIVILEGES ON explo_control.* TO 'explo_control'@'%';

CREATE USER IF NOT EXISTS 'explo_provisioner'@'%' IDENTIFIED BY '$PROVISIONER_DB_PASSWORD';
ALTER USER 'explo_provisioner'@'%' IDENTIFIED BY '$PROVISIONER_DB_PASSWORD';

DELIMITER //
CREATE OR REPLACE PROCEDURE explo_control.provision_tenant(
    IN p_user_id CHAR(36),
    IN p_database VARCHAR(64),
    IN p_write_user VARCHAR(32),
    IN p_write_password VARCHAR(128),
    IN p_read_user VARCHAR(32),
    IN p_read_password VARCHAR(128)
)
SQL SECURITY DEFINER
BEGIN
    IF NOT EXISTS (SELECT 1 FROM explo_control.tenant_allocations WHERE user_id = p_user_id AND database_name = p_database)
       OR p_database NOT REGEXP '^explo_t_[0-9a-f]+
       OR CHAR_LENGTH(p_write_user) <> 30
       OR p_read_user NOT REGEXP '^explo_r_[0-9a-f]+$'
       OR CHAR_LENGTH(p_read_user) <> 30
       OR CHAR_LENGTH(p_write_password) < 40
       OR CHAR_LENGTH(p_write_password) > 64
       OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$'
       OR CHAR_LENGTH(p_read_password) < 40
       OR CHAR_LENGTH(p_read_password) > 64
       OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input';
    END IF;

    SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//
DELIMITER ;

GRANT EXECUTE ON PROCEDURE explo_control.provision_tenant TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.create_verify_database TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.drop_verify_database TO 'explo_provisioner'@'%';

-- Restore verification is isolated to disposable databases with a strict prefix.
GRANT ALL PRIVILEGES ON \`explo\_verify\_%\`.* TO 'explo_provisioner'@'%';

FLUSH PRIVILEGES;
SQL
INIT_SCRIPT

chmod 755 /bootstrap/10-explo-multi-user.sh
echo '[bootstrap] Initialization files are ready.'

       OR CHAR_LENGTH(p_database) <> 40
       OR p_write_user <> CONCAT('explo_w_', SUBSTRING(p_database, 9, 22))
       OR p_read_user <> CONCAT('explo_r_', SUBSTRING(p_database, 9, 22))
       OR p_write_user NOT REGEXP '^explo_w_[0-9a-f]+
       OR CHAR_LENGTH(p_write_user) <> 30
       OR p_read_user NOT REGEXP '^explo_r_[0-9a-f]+$'
       OR CHAR_LENGTH(p_read_user) <> 30
       OR CHAR_LENGTH(p_write_password) < 40
       OR CHAR_LENGTH(p_write_password) > 64
       OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$'
       OR CHAR_LENGTH(p_read_password) < 40
       OR CHAR_LENGTH(p_read_password) > 64
       OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input';
    END IF;

    SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//
DELIMITER ;

GRANT EXECUTE ON PROCEDURE explo_control.provision_tenant TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.create_verify_database TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.drop_verify_database TO 'explo_provisioner'@'%';

-- Restore verification is isolated to disposable databases with a strict prefix.
GRANT ALL PRIVILEGES ON \`explo\_verify\_%\`.* TO 'explo_provisioner'@'%';

FLUSH PRIVILEGES;
SQL
INIT_SCRIPT

chmod 755 /bootstrap/10-explo-multi-user.sh
echo '[bootstrap] Initialization files are ready.'

       OR CHAR_LENGTH(p_write_user) <> 30
       OR p_read_user NOT REGEXP '^explo_r_[0-9a-f]+$'
       OR CHAR_LENGTH(p_read_user) <> 30
       OR CHAR_LENGTH(p_write_password) < 40
       OR CHAR_LENGTH(p_write_password) > 64
       OR p_write_password NOT REGEXP '^[A-Za-z0-9_-]+$'
       OR CHAR_LENGTH(p_read_password) < 40
       OR CHAR_LENGTH(p_read_password) > 64
       OR p_read_password NOT REGEXP '^[A-Za-z0-9_-]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid tenant provisioning input';
    END IF;

    SET @explo_sql = CONCAT('CREATE DATABASE IF NOT EXISTS ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_write_user), '@''%'' IDENTIFIED BY ', QUOTE(p_write_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_write_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('CREATE USER IF NOT EXISTS ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('ALTER USER ', QUOTE(p_read_user), '@''%'' IDENTIFIED BY ', QUOTE(p_read_password));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;

    SET @explo_sql = CONCAT('GRANT SELECT ON ', CHAR(96), p_database, CHAR(96), '.* TO ', QUOTE(p_read_user), '@''%''');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.create_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('CREATE DATABASE ', CHAR(96), p_database, CHAR(96), ' CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci');
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//

CREATE OR REPLACE PROCEDURE explo_control.drop_verify_database(IN p_database VARCHAR(64))
SQL SECURITY DEFINER
BEGIN
    IF p_database NOT REGEXP '^explo_verify_[0-9]+$' THEN
        SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'invalid verification database identifier';
    END IF;
    SET @explo_sql = CONCAT('DROP DATABASE IF EXISTS ', CHAR(96), p_database, CHAR(96));
    PREPARE explo_stmt FROM @explo_sql;
    EXECUTE explo_stmt;
    DEALLOCATE PREPARE explo_stmt;
END//
DELIMITER ;

GRANT EXECUTE ON PROCEDURE explo_control.provision_tenant TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.create_verify_database TO 'explo_provisioner'@'%';
GRANT EXECUTE ON PROCEDURE explo_control.drop_verify_database TO 'explo_provisioner'@'%';

-- Restore verification is isolated to disposable databases with a strict prefix.
GRANT ALL PRIVILEGES ON \`explo\_verify\_%\`.* TO 'explo_provisioner'@'%';

FLUSH PRIVILEGES;
SQL
INIT_SCRIPT

chmod 755 /bootstrap/10-explo-multi-user.sh
echo '[bootstrap] Initialization files are ready.'
