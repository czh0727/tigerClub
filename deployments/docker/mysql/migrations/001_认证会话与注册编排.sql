USE tigerclub;

CREATE TABLE IF NOT EXISTS user_registration (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  auth_id BIGINT NOT NULL,
  nickname VARCHAR(64) NOT NULL,
  status TINYINT NOT NULL DEFAULT 0,
  retry_count INT NOT NULL DEFAULT 0,
  next_retry_at DATETIME(6),
  last_error_code VARCHAR(64),
  expired_at DATETIME(6) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  UNIQUE KEY uk_registration_user(user_id),
  UNIQUE KEY uk_registration_auth(auth_id),
  KEY idx_registration_retry(status, next_retry_at)
);

CREATE TABLE IF NOT EXISTS id_sequence (
  biz_tag VARCHAR(64) PRIMARY KEY,
  next_id BIGINT NOT NULL,
  version BIGINT NOT NULL DEFAULT 0,
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6)
);

INSERT INTO id_sequence(biz_tag, next_id, version)
VALUES
  ('user', 1000000, 0),
  ('user_auth', 1000000, 0),
  ('user_registration', 1000000, 0),
  ('user_session', 1000000, 0)
ON DUPLICATE KEY UPDATE biz_tag = VALUES(biz_tag);

DROP PROCEDURE IF EXISTS tigerclub_add_column_if_missing;

DELIMITER //

CREATE PROCEDURE tigerclub_add_column_if_missing(
  IN table_name_value VARCHAR(64),
  IN column_name_value VARCHAR(64),
  IN column_definition_value VARCHAR(512)
)
BEGIN
  IF NOT EXISTS (
    SELECT 1
    FROM information_schema.columns
    WHERE table_schema = DATABASE()
      AND table_name = table_name_value
      AND column_name = column_name_value
  ) THEN
    SET @ddl = CONCAT(
      'ALTER TABLE `',
      table_name_value,
      '` ADD COLUMN `',
      column_name_value,
      '` ',
      column_definition_value
    );
    PREPARE statement FROM @ddl;
    EXECUTE statement;
    DEALLOCATE PREPARE statement;
  END IF;
END//

DELIMITER ;

CALL tigerclub_add_column_if_missing('user_token', 'session_id', 'BIGINT NULL AFTER `id`');
CALL tigerclub_add_column_if_missing('user_token', 'access_token_hash', 'CHAR(64) NULL AFTER `user_id`');
CALL tigerclub_add_column_if_missing('user_token', 'access_expired_at', 'DATETIME(6) NULL AFTER `access_token_hash`');
CALL tigerclub_add_column_if_missing('user_token', 'version', 'BIGINT NOT NULL DEFAULT 0 AFTER `expired_at`');
CALL tigerclub_add_column_if_missing('user_token', 'last_seen_at', 'DATETIME(6) NULL AFTER `version`');
CALL tigerclub_add_column_if_missing('user_token', 'updated_at', 'DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) AFTER `created_at`');

DROP PROCEDURE tigerclub_add_column_if_missing;

DROP PROCEDURE IF EXISTS tigerclub_add_index_if_missing;

DELIMITER //

CREATE PROCEDURE tigerclub_add_index_if_missing(
  IN table_name_value VARCHAR(64),
  IN index_name_value VARCHAR(64),
  IN index_definition_value VARCHAR(512)
)
BEGIN
  IF NOT EXISTS (
    SELECT 1
    FROM information_schema.statistics
    WHERE table_schema = DATABASE()
      AND table_name = table_name_value
      AND index_name = index_name_value
  ) THEN
    SET @ddl = CONCAT(
      'ALTER TABLE `',
      table_name_value,
      '` ADD ',
      index_definition_value
    );
    PREPARE statement FROM @ddl;
    EXECUTE statement;
    DEALLOCATE PREPARE statement;
  END IF;
END//

DELIMITER ;

CALL tigerclub_add_index_if_missing('user_token', 'uk_session_id', 'UNIQUE KEY `uk_session_id` (`session_id`)');
CALL tigerclub_add_index_if_missing('user_token', 'uk_access_token_hash', 'UNIQUE KEY `uk_access_token_hash` (`access_token_hash`)');
CALL tigerclub_add_index_if_missing('user_token', 'uk_refresh_token_hash', 'UNIQUE KEY `uk_refresh_token_hash` (`refresh_token_hash`)');
CALL tigerclub_add_index_if_missing('user_token', 'idx_user_session', 'KEY `idx_user_session` (`user_id`, `revoked_at`, `expired_at`)');

DROP PROCEDURE tigerclub_add_index_if_missing;
