-- Категория автора обязательна
ALTER TABLE author
    ALTER COLUMN category SET DEFAULT 'Другое';

ALTER TABLE author
    ALTER COLUMN category SET NOT NULL;
