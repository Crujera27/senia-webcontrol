CREATE TABLE IF NOT EXISTS `policy_profiles` (
  `id` INT AUTO_INCREMENT PRIMARY KEY,
  `name` VARCHAR(100) UNIQUE NOT NULL,
  `description` TEXT,
  `excluded_categories` JSON,
  `created_at` TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO `policy_profiles` (`name`, `description`, `excluded_categories`) VALUES
('Block Everything', 'Default policy - blocks all categories', JSON_ARRAY()),
('Anarchy', 'Allow everything', JSON_ARRAY('ai', 'games', 'social')),
('Allow AI Sites', 'Allow AI sites only, block games and social media', JSON_ARRAY('ai')),
('Block Games', 'Block games only', JSON_ARRAY('ai', 'social')),
('Block Social Media', 'Block social media only', JSON_ARRAY('ai', 'games'));

ALTER TABLE `runners` ADD COLUMN IF NOT EXISTS `classroom_number` INT DEFAULT NULL;

CREATE INDEX IF NOT EXISTS `idx_classroom_number` ON `runners` (`classroom_number`);

CREATE TABLE IF NOT EXISTS `classroom_policies` (
  `id` INT AUTO_INCREMENT PRIMARY KEY,
  `classroom_number` INT NOT NULL UNIQUE,
  `active_profile_id` INT DEFAULT NULL,
  `active_teacher_device_id` VARCHAR(64) DEFAULT NULL,
  `profile_activated_at` TIMESTAMP NULL,
  `created_at` TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
  `updated_at` TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  INDEX `idx_active_profile_id` (`active_profile_id`),
  INDEX `idx_active_teacher_device_id` (`active_teacher_device_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
