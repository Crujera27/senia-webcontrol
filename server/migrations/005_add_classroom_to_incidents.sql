ALTER TABLE `block_incidents` ADD COLUMN `classroom_id` INT DEFAULT NULL AFTER `active_users`;
CREATE INDEX `idx_classroom_id` ON `block_incidents` (`classroom_id`);
