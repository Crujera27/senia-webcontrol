DROP TABLE IF EXISTS analysis_results;
DROP TABLE IF EXISTS analysis_queue;

CREATE TABLE analysis_queue (
    id INT AUTO_INCREMENT PRIMARY KEY,
    hostname_id BIGINT NOT NULL,
    model_name VARCHAR(100) NOT NULL,
    attempts INT DEFAULT 1,
    last_attempt_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    result ENUM('ai','games','social','other','failed') NULL,
    confidence_score DECIMAL(3,2) NULL, -- 0.00 to 1.00
    error_details TEXT,
    FOREIGN KEY (hostname_id) REFERENCES hostnames(id) ON DELETE CASCADE,
    UNIQUE KEY unique_hostname_model (hostname_id, model_name)
);

CREATE TABLE analysis_results (
    id INT AUTO_INCREMENT PRIMARY KEY,
    hostname_id BIGINT NOT NULL,
    final_decision ENUM('ai','games','social','other','inconclusive') NOT NULL,
    ai_votes INT DEFAULT 0,
    not_ai_votes INT DEFAULT 0,
    total_analyses INT DEFAULT 0,
    analyzed_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (hostname_id) REFERENCES hostnames(id) ON DELETE CASCADE,
    UNIQUE KEY unique_hostname_result (hostname_id)
);