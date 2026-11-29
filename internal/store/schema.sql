CREATE TABLE IF NOT EXISTS users (
    id         TEXT PRIMARY KEY,
    nickname   TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS matches (
    id           TEXT PRIMARY KEY,
    game_id      TEXT NOT NULL,
    config_json  TEXT NOT NULL,
    seed         BLOB NOT NULL,
    players_json TEXT NOT NULL,
    control_json TEXT NOT NULL DEFAULT '{}',
    clock_json   TEXT NOT NULL DEFAULT '{}',
    version      INTEGER NOT NULL DEFAULT 0,
    status       TEXT NOT NULL,
    result_json  TEXT,
    created_at   INTEGER NOT NULL,
    finished_at  INTEGER
);

CREATE TABLE IF NOT EXISTS match_events (
    match_id    TEXT NOT NULL,
    version     INTEGER NOT NULL,
    seat_id     TEXT NOT NULL,
    action_id   TEXT NOT NULL,
    action_json TEXT NOT NULL,
    event_json  TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (match_id, version),
    UNIQUE (match_id, seat_id, action_id),
    FOREIGN KEY (match_id) REFERENCES matches(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS match_snapshots (
    match_id   TEXT NOT NULL,
    version    INTEGER NOT NULL,
    state_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (match_id, version),
    FOREIGN KEY (match_id) REFERENCES matches(id) ON DELETE CASCADE
);
