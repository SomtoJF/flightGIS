CREATE INDEX idx_messages_text_search
    ON messages USING GIN (to_tsvector('english', message_text));
