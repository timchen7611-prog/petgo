-- 根据 internal/domain/model.go 业务实体反推生成的 MySQL 8 建表脚本
-- 注：项目在 APP_ENV=dev 或 AUTO_MIGRATE=true 启动时也会通过 GORM AutoMigrate 自动建表，
--     空库首次启动会自动写入演示账号（owner/vet/vet2/vet3/admin）与演示宠物“小白”。

CREATE TABLE IF NOT EXISTS `wm_user` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `username` VARCHAR(64) NOT NULL,
  `password_hash` LONGTEXT NOT NULL,
  `nickname` VARCHAR(64) NOT NULL,
  `phone` VARCHAR(32) DEFAULT NULL,
  `avatar_url` LONGTEXT DEFAULT NULL,
  `real_name` VARCHAR(64) DEFAULT NULL,
  `emergency_contact` VARCHAR(64) DEFAULT NULL,
  `wx_openid` VARCHAR(64) DEFAULT NULL,
  `wx_unionid` VARCHAR(64) DEFAULT NULL,
  `enabled` TINYINT(1) NOT NULL DEFAULT 1,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_user_username` (`username`),
  UNIQUE KEY `idx_wm_user_wx_openid` (`wx_openid`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_user_role` (
  `user_id` BIGINT NOT NULL,
  `role` VARCHAR(32) NOT NULL,
  PRIMARY KEY (`user_id`, `role`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_vet_profile` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `user_id` BIGINT NOT NULL,
  `specializations` VARCHAR(1000) DEFAULT NULL,
  `availability` VARCHAR(32) NOT NULL,
  `qualification_status` VARCHAR(32) NOT NULL,
  `certificate_number` LONGTEXT DEFAULT NULL,
  `certificate_url` LONGTEXT DEFAULT NULL,
  `qualification_remark` LONGTEXT DEFAULT NULL,
  `acceptance_rate` DECIMAL(12,2) NOT NULL,
  `response_score` DECIMAL(12,2) NOT NULL,
  `rating` DECIMAL(12,2) NOT NULL,
  `longitude` DECIMAL(12,6) DEFAULT NULL,
  `latitude` DECIMAL(12,6) DEFAULT NULL,
  `consecutive_rejects` BIGINT NOT NULL DEFAULT 0,
  `suspended_until` DATETIME(3) DEFAULT NULL,
  `pending_balance` DECIMAL(12,2) NOT NULL,
  `available_balance` DECIMAL(12,2) NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_vet_profile_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_pet` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `owner_id` BIGINT NOT NULL,
  `name` VARCHAR(50) NOT NULL,
  `gender` VARCHAR(10) DEFAULT NULL,
  `category` VARCHAR(20) DEFAULT NULL,
  `breed` VARCHAR(100) DEFAULT NULL,
  `birthday` DATE DEFAULT NULL,
  `weight_kg` DECIMAL(10,2) DEFAULT NULL,
  `sterilized` TINYINT(1) DEFAULT NULL,
  `avatar_url` LONGTEXT DEFAULT NULL,
  `chip_number` VARCHAR(100) DEFAULT NULL,
  `medical_history` VARCHAR(3000) DEFAULT NULL,
  `allergies` VARCHAR(1000) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_pet_owner_id` (`owner_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_vaccine_record` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `pet_id` BIGINT NOT NULL,
  `vaccine_name` VARCHAR(100) DEFAULT NULL,
  `vaccinated_at` DATE DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_vaccine_record_pet_id` (`pet_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_consultation_order` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `version` BIGINT NOT NULL DEFAULT 0,
  `order_number` VARCHAR(40) NOT NULL,
  `owner_id` BIGINT NOT NULL,
  `pet_id` BIGINT NOT NULL,
  `veterinarian_id` BIGINT DEFAULT NULL,
  `type` VARCHAR(32) NOT NULL,
  `status` VARCHAR(32) NOT NULL,
  `symptom_tags` VARCHAR(1000) NOT NULL,
  `symptom_description` VARCHAR(4000) NOT NULL,
  `symptom_duration` VARCHAR(200) DEFAULT NULL,
  `medication` VARCHAR(2000) DEFAULT NULL,
  `clinic_examination` VARCHAR(2000) DEFAULT NULL,
  `media_urls` VARCHAR(4000) DEFAULT NULL,
  `amount` DECIMAL(10,2) NOT NULL,
  `coupon_id` BIGINT DEFAULT NULL,
  `coupon_discount` DECIMAL(10,2) NOT NULL DEFAULT 0.00,
  `paid_amount` DECIMAL(10,2) NOT NULL,
  `refund_amount` DECIMAL(10,2) NOT NULL,
  `platform_income` DECIMAL(10,2) DEFAULT NULL,
  `veterinarian_income` DECIMAL(10,2) DEFAULT NULL,
  `payment_number` VARCHAR(64) DEFAULT NULL,
  `payment_channel` VARCHAR(32) DEFAULT NULL,
  `payment_status` VARCHAR(32) NOT NULL DEFAULT 'UNPAID',
  `wx_out_trade_no` VARCHAR(64) DEFAULT NULL,
  `wx_transaction_id` VARCHAR(64) DEFAULT NULL,
  `paid_at` DATETIME(3) DEFAULT NULL,
  `payment_deadline` DATETIME(3) DEFAULT NULL,
  `refund_number` VARCHAR(64) DEFAULT NULL,
  `wx_refund_id` VARCHAR(64) DEFAULT NULL,
  `refund_status` VARCHAR(32) DEFAULT NULL,
  `refund_reason` VARCHAR(255) DEFAULT NULL,
  `refunded_at` DATETIME(3) DEFAULT NULL,
  `settlement_status` VARCHAR(32) DEFAULT NULL,
  `candidate_vet_ids` VARCHAR(1000) DEFAULT NULL,
  `rejected_vet_ids` VARCHAR(1000) DEFAULT NULL,
  `match_deadline` DATETIME(3) DEFAULT NULL,
  `accepted_at` DATETIME(3) DEFAULT NULL,
  `consultation_ends_at` DATETIME(3) DEFAULT NULL,
  `completed_at` DATETIME(3) DEFAULT NULL,
  `cancelled_at` DATETIME(3) DEFAULT NULL,
  `cancel_reason` VARCHAR(500) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  `diagnosis` VARCHAR(3000) DEFAULT NULL,
  `medication_advice` VARCHAR(3000) DEFAULT NULL,
  `rating` BIGINT DEFAULT NULL,
  `review_comment` VARCHAR(2000) DEFAULT NULL,
  `complaint_content` VARCHAR(2000) DEFAULT NULL,
  `complaint_status` VARCHAR(32) DEFAULT NULL,
  `complaint_remark` VARCHAR(1000) DEFAULT NULL,
  `complaint_resolved_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_consultation_order_order_number` (`order_number`),
  KEY `idx_wm_consultation_order_owner_id` (`owner_id`),
  KEY `idx_wm_consultation_order_status` (`status`),
  KEY `idx_wm_consultation_order_wx_out_trade_no` (`wx_out_trade_no`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_consultation_message` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `order_id` BIGINT NOT NULL,
  `sender_id` BIGINT NOT NULL,
  `type` VARCHAR(32) NOT NULL,
  `content` VARCHAR(6000) DEFAULT NULL,
  `media_url` LONGTEXT DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_consultation_message_order_id` (`order_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_consultation_read_cursor` (
  `order_id` BIGINT NOT NULL,
  `user_id` BIGINT NOT NULL,
  `last_read_msg_id` BIGINT NOT NULL DEFAULT 0,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`order_id`, `user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_coupon` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `owner_id` BIGINT NOT NULL,
  `reason` VARCHAR(200) DEFAULT NULL,
  `amount` DECIMAL(10,2) NOT NULL,
  `expires_at` DATETIME(3) DEFAULT NULL,
  `used` TINYINT(1) NOT NULL DEFAULT 0,
  `created_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_coupon_owner_id` (`owner_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_withdrawal` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `veterinarian_id` BIGINT NOT NULL,
  `gross_amount` DECIMAL(12,2) NOT NULL,
  `handling_fee` DECIMAL(12,2) NOT NULL,
  `income_tax` DECIMAL(12,2) NOT NULL,
  `net_amount` DECIMAL(12,2) NOT NULL,
  `status` VARCHAR(32) NOT NULL,
  `bank_account_masked` VARCHAR(64) DEFAULT NULL,
  `audit_remark` VARCHAR(1000) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_withdrawal_veterinarian_id` (`veterinarian_id`),
  KEY `idx_wm_withdrawal_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_audit_log` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `operator_id` BIGINT DEFAULT NULL,
  `action` VARCHAR(64) DEFAULT NULL,
  `target_type` VARCHAR(64) DEFAULT NULL,
  `target_id` VARCHAR(64) DEFAULT NULL,
  `detail` VARCHAR(1000) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_payment_order` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `order_id` BIGINT NOT NULL,
  `order_number` VARCHAR(40) NOT NULL,
  `user_id` BIGINT NOT NULL,
  `out_trade_no` VARCHAR(64) NOT NULL,
  `channel` VARCHAR(32) NOT NULL,
  `status` VARCHAR(32) NOT NULL,
  `amount` DECIMAL(10,2) NOT NULL,
  `coupon_id` BIGINT DEFAULT NULL,
  `discount` DECIMAL(10,2) NOT NULL DEFAULT 0.00,
  `payable_amount` DECIMAL(10,2) NOT NULL,
  `prepay_id` VARCHAR(128) DEFAULT NULL,
  `transaction_id` VARCHAR(64) DEFAULT NULL,
  `open_id` VARCHAR(64) DEFAULT NULL,
  `mock` TINYINT(1) NOT NULL DEFAULT 0,
  `notify_raw` VARCHAR(2000) DEFAULT NULL,
  `paid_at` DATETIME(3) DEFAULT NULL,
  `closed_at` DATETIME(3) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_payment_order_out_trade_no` (`out_trade_no`),
  KEY `idx_wm_payment_order_order_id` (`order_id`),
  KEY `idx_wm_payment_order_user_id` (`user_id`),
  KEY `idx_wm_payment_order_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_refund_order` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `order_id` BIGINT NOT NULL,
  `order_number` VARCHAR(40) NOT NULL,
  `user_id` BIGINT NOT NULL,
  `out_trade_no` VARCHAR(64) DEFAULT NULL,
  `transaction_id` VARCHAR(64) DEFAULT NULL,
  `out_refund_no` VARCHAR(64) NOT NULL,
  `wx_refund_id` VARCHAR(64) DEFAULT NULL,
  `channel` VARCHAR(32) NOT NULL,
  `status` VARCHAR(32) NOT NULL,
  `refund_amount` DECIMAL(10,2) NOT NULL,
  `handling_fee` DECIMAL(10,2) NOT NULL DEFAULT 0.00,
  `reason` VARCHAR(255) DEFAULT NULL,
  `mock` TINYINT(1) NOT NULL DEFAULT 0,
  `notify_raw` VARCHAR(2000) DEFAULT NULL,
  `refunded_at` DATETIME(3) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_refund_order_out_refund_no` (`out_refund_no`),
  KEY `idx_wm_refund_order_order_id` (`order_id`),
  KEY `idx_wm_refund_order_user_id` (`user_id`),
  KEY `idx_wm_refund_order_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_wallet_ledger` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `veterinarian_id` BIGINT NOT NULL,
  `type` VARCHAR(32) NOT NULL,
  `amount` DECIMAL(12,2) NOT NULL,
  `pending_after` DECIMAL(12,2) NOT NULL,
  `available_after` DECIMAL(12,2) NOT NULL,
  `related_type` VARCHAR(32) DEFAULT NULL,
  `related_id` VARCHAR(64) DEFAULT NULL,
  `remark` VARCHAR(255) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_wallet_ledger_vet_id` (`veterinarian_id`),
  KEY `idx_wm_wallet_ledger_type` (`type`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_ai_session` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `session_no` VARCHAR(40) NOT NULL,
  `owner_id` BIGINT NOT NULL,
  `pet_id` BIGINT DEFAULT NULL,
  `mode` VARCHAR(32) NOT NULL DEFAULT 'AUTO',
  `stage` VARCHAR(32) NOT NULL DEFAULT 'INIT',
  `status` VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
  `risk_level` VARCHAR(32) NOT NULL DEFAULT 'LOW',
  `emergency_flag` TINYINT(1) NOT NULL DEFAULT 0,
  `emergency_code` VARCHAR(64) DEFAULT NULL,
  `emergency_summary` VARCHAR(1000) DEFAULT NULL,
  `title` VARCHAR(120) NOT NULL,
  `state_json` TEXT NOT NULL,
  `linked_order_id` BIGINT DEFAULT NULL,
  `turn_count` INT NOT NULL DEFAULT 0,
  `last_active_at` DATETIME(3) DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  `updated_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_wm_ai_session_session_no` (`session_no`),
  KEY `idx_wm_ai_session_owner_id` (`owner_id`),
  KEY `idx_wm_ai_session_pet_id` (`pet_id`),
  KEY `idx_wm_ai_session_mode` (`mode`),
  KEY `idx_wm_ai_session_status` (`status`),
  KEY `idx_wm_ai_session_risk_level` (`risk_level`),
  KEY `idx_wm_ai_session_linked_order_id` (`linked_order_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `wm_ai_message` (
  `id` BIGINT NOT NULL AUTO_INCREMENT,
  `session_id` BIGINT NOT NULL,
  `role` VARCHAR(20) NOT NULL,
  `content` TEXT NOT NULL,
  `mode` VARCHAR(32) NOT NULL,
  `stage` VARCHAR(32) NOT NULL,
  `risk_level` VARCHAR(32) NOT NULL DEFAULT 'LOW',
  `guardrail_hit` TINYINT(1) NOT NULL DEFAULT 0,
  `provider` VARCHAR(32) DEFAULT NULL,
  `model` VARCHAR(64) DEFAULT NULL,
  `metadata_json` TEXT DEFAULT NULL,
  `created_at` DATETIME(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_wm_ai_message_session_id` (`session_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
