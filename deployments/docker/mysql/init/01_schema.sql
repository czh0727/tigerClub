CREATE DATABASE IF NOT EXISTS tigerclub CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
USE tigerclub;

CREATE TABLE IF NOT EXISTS user_profile (
  id BIGINT PRIMARY KEY,
  nickname VARCHAR(64) NOT NULL,
  avatar_url VARCHAR(255),
  bio VARCHAR(255),
  credit_score INT NOT NULL DEFAULT 60,
  deal_count INT NOT NULL DEFAULT 0,
  publish_count INT NOT NULL DEFAULT 0,
  follower_count INT NOT NULL DEFAULT 0,
  following_count INT NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_auth (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  account VARCHAR(128) NOT NULL,
  account_type TINYINT NOT NULL,
  password_hash VARCHAR(255) NOT NULL,
  salt VARCHAR(64) NOT NULL,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_account(account_type, account),
  KEY idx_user_id(user_id)
);

CREATE TABLE IF NOT EXISTS user_token (
  id BIGINT PRIMARY KEY,
  session_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  access_token_hash CHAR(64) NOT NULL,
  access_expired_at DATETIME(6) NOT NULL,
  refresh_token_hash CHAR(64) NOT NULL,
  device_id VARCHAR(128),
  device_name VARCHAR(128),
  expired_at DATETIME(6) NOT NULL,
  version BIGINT NOT NULL DEFAULT 0,
  last_seen_at DATETIME(6),
  revoked_at DATETIME(6),
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  UNIQUE KEY uk_session_id(session_id),
  UNIQUE KEY uk_access_token_hash(access_token_hash),
  UNIQUE KEY uk_refresh_token_hash(refresh_token_hash),
  KEY idx_user_session(user_id, revoked_at, expired_at)
);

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

CREATE TABLE IF NOT EXISTS item (
  id BIGINT PRIMARY KEY,
  seller_id BIGINT NOT NULL,
  category_id BIGINT NOT NULL,
  title VARCHAR(128) NOT NULL,
  description TEXT,
  price DECIMAL(10,2) NOT NULL,
  condition_level TINYINT NOT NULL DEFAULT 1,
  status TINYINT NOT NULL,
  stock INT NOT NULL DEFAULT 1,
  city_code VARCHAR(32) NOT NULL,
  audit_status TINYINT NOT NULL DEFAULT 0,
  version INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_seller_status(seller_id, status),
  KEY idx_category_status(category_id, status),
  KEY idx_city_status(city_code, status)
);

CREATE TABLE IF NOT EXISTS item_media (
  id BIGINT PRIMARY KEY,
  item_id BIGINT NOT NULL,
  media_url VARCHAR(255) NOT NULL,
  sort_no INT NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_item_id(item_id)
);

CREATE TABLE IF NOT EXISTS comment (
  id BIGINT PRIMARY KEY,
  item_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  parent_id BIGINT NOT NULL DEFAULT 0,
  root_id BIGINT NOT NULL DEFAULT 0,
  content VARCHAR(1000) NOT NULL,
  status TINYINT NOT NULL DEFAULT 1,
  like_count INT NOT NULL DEFAULT 0,
  reply_count INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_item_root_time(item_id, root_id, created_at),
  KEY idx_user_id(user_id)
);

CREATE TABLE IF NOT EXISTS relation (
  id BIGINT PRIMARY KEY,
  follower_id BIGINT NOT NULL,
  followee_id BIGINT NOT NULL,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_follow(follower_id, followee_id),
  KEY idx_followee(followee_id, status)
);

CREATE TABLE IF NOT EXISTS favorite (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  item_id BIGINT NOT NULL,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_user_item(user_id, item_id)
);

CREATE TABLE IF NOT EXISTS like_record (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  target_type TINYINT NOT NULL,
  target_id BIGINT NOT NULL,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_user_target(user_id, target_type, target_id)
);

CREATE TABLE IF NOT EXISTS trade_order (
  id BIGINT PRIMARY KEY,
  order_no VARCHAR(64) NOT NULL,
  buyer_id BIGINT NOT NULL,
  seller_id BIGINT NOT NULL,
  item_id BIGINT NOT NULL,
  amount DECIMAL(10,2) NOT NULL,
  status TINYINT NOT NULL,
  request_id VARCHAR(128) NOT NULL,
  paid_at DATETIME,
  shipped_at DATETIME,
  finished_at DATETIME,
  canceled_at DATETIME,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_order_no(order_no),
  UNIQUE KEY uk_buyer_request(buyer_id, request_id),
  KEY idx_buyer_time(buyer_id, created_at),
  KEY idx_seller_time(seller_id, created_at),
  KEY idx_item_status(item_id, status)
);

CREATE TABLE IF NOT EXISTS conversation (
  id BIGINT PRIMARY KEY,
  buyer_id BIGINT NOT NULL,
  seller_id BIGINT NOT NULL,
  item_id BIGINT NOT NULL,
  last_message_id BIGINT,
  last_message_text VARCHAR(255),
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uk_buyer_seller_item(buyer_id, seller_id, item_id)
);

CREATE TABLE IF NOT EXISTS message (
  id BIGINT PRIMARY KEY,
  conversation_id BIGINT NOT NULL,
  sender_id BIGINT NOT NULL,
  content VARCHAR(2000) NOT NULL,
  msg_type TINYINT NOT NULL DEFAULT 1,
  seq BIGINT NOT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uk_conversation_seq(conversation_id, seq),
  KEY idx_conversation_time(conversation_id, created_at)
);

CREATE TABLE IF NOT EXISTS notify_message (
  id BIGINT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  source_event_id VARCHAR(128) NOT NULL,
  notify_type TINYINT NOT NULL,
  title VARCHAR(128) NOT NULL,
  content VARCHAR(512) NOT NULL,
  target_type TINYINT,
  target_id BIGINT,
  read_at DATETIME,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uk_user_event(user_id, source_event_id),
  KEY idx_user_time(user_id, created_at)
);

CREATE TABLE IF NOT EXISTS counter_snapshot (
  id BIGINT PRIMARY KEY,
  target_type TINYINT NOT NULL,
  target_id BIGINT NOT NULL,
  view_count BIGINT NOT NULL DEFAULT 0,
  like_count BIGINT NOT NULL DEFAULT 0,
  favorite_count BIGINT NOT NULL DEFAULT 0,
  comment_count BIGINT NOT NULL DEFAULT 0,
  deal_count BIGINT NOT NULL DEFAULT 0,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_target(target_type, target_id)
);

CREATE TABLE IF NOT EXISTS event_outbox (
  id BIGINT PRIMARY KEY,
  event_id VARCHAR(128) NOT NULL,
  event_type VARCHAR(128) NOT NULL,
  aggregate_id VARCHAR(128) NOT NULL,
  payload TEXT NOT NULL,
  status TINYINT NOT NULL DEFAULT 0,
  retry_count INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uk_event_id(event_id),
  KEY idx_status_time(status, created_at)
);

CREATE TABLE IF NOT EXISTS event_consume_log (
  id BIGINT PRIMARY KEY,
  consumer_group VARCHAR(128) NOT NULL,
  event_id VARCHAR(128) NOT NULL,
  status TINYINT NOT NULL,
  consumed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uk_consumer_event(consumer_group, event_id)
);

CREATE TABLE IF NOT EXISTS category (
  id BIGINT PRIMARY KEY,
  parent_id BIGINT NOT NULL DEFAULT 0,
  name VARCHAR(64) NOT NULL,
  sort_no INT NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 1,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  KEY idx_parent(parent_id, status)
);

CREATE TABLE IF NOT EXISTS city_config (
  id BIGINT PRIMARY KEY,
  city_code VARCHAR(32) NOT NULL,
  city_name VARCHAR(64) NOT NULL,
  province_code VARCHAR(32),
  province_name VARCHAR(64),
  sort_no INT NOT NULL DEFAULT 0,
  status TINYINT NOT NULL DEFAULT 1,
  UNIQUE KEY uk_city_code(city_code)
);
