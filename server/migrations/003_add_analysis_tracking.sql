ALTER TABLE hostnames ADD COLUMN IF NOT EXISTS analyzed_at TIMESTAMP NULL;
ALTER TABLE hostnames ADD COLUMN IF NOT EXISTS analysis_status ENUM('pending','completed','failed') DEFAULT 'pending';

CREATE TABLE IF NOT EXISTS analysis_queue (
    id INT AUTO_INCREMENT PRIMARY KEY,
    hostname_id BIGINT NOT NULL,
    model_name VARCHAR(100) NOT NULL,
    attempts INT DEFAULT 1,
    last_attempt_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    result ENUM('ai','not_ai','failed') NULL,
    confidence_score DECIMAL(3,2) NULL, -- 0.00 to 1.00
    error_details TEXT,
    FOREIGN KEY (hostname_id) REFERENCES hostnames(id) ON DELETE CASCADE,
    UNIQUE KEY unique_hostname_model (hostname_id, model_name)
);

CREATE TABLE IF NOT EXISTS analysis_results (
    id INT AUTO_INCREMENT PRIMARY KEY,
    hostname_id BIGINT NOT NULL,
    final_decision ENUM('ai','not_ai','inconclusive') NOT NULL,
    ai_votes INT DEFAULT 0,
    not_ai_votes INT DEFAULT 0,
    total_analyses INT DEFAULT 0,
    analyzed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (hostname_id) REFERENCES hostnames(id) ON DELETE CASCADE,
    UNIQUE KEY unique_hostname_result (hostname_id)
);