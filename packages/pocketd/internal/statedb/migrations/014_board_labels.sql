CREATE TABLE board_labels (
    name TEXT PRIMARY KEY,
    color TEXT NOT NULL,
    created_at INTEGER NOT NULL
);

INSERT INTO board_labels (name, color, created_at) VALUES
    ('Bug', '#eb5757', 0),
    ('Feature', '#bb87fc', 1),
    ('Docs', '#4ea7fc', 2),
    ('Infra', '#f2994a', 3);
