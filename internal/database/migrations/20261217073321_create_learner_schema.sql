-- +goose Up
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE CHECK (email = lower(btrim(email))),
    password_hash TEXT NOT NULL,
    first_name TEXT NOT NULL,
    last_name TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id),
    token_hash BYTEA NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);

CREATE TABLE learners (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL UNIQUE REFERENCES users(id),
    time_zone TEXT NOT NULL,
    weekly_budget_minutes INTEGER NOT NULL DEFAULT 270 CHECK (weekly_budget_minutes >= 0),
    allocation_unit_minutes INTEGER NOT NULL DEFAULT 15 CHECK (allocation_unit_minutes > 0),
    preferred_session_minutes INTEGER NOT NULL DEFAULT 45 CHECK (preferred_session_minutes > 0),
    minimum_session_minutes INTEGER NOT NULL DEFAULT 10 CHECK (minimum_session_minutes > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (minimum_session_minutes <= preferred_session_minutes)
);

CREATE TABLE languages (
    code TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    variant TEXT NOT NULL DEFAULT ''
);

CREATE TABLE learner_languages (
    learner_id UUID NOT NULL REFERENCES learners(id),
    language_code TEXT NOT NULL REFERENCES languages(code),
    mode TEXT NOT NULL CHECK (mode IN ('active', 'paused', 'exposure_only', 'native')),
    priority_rank INTEGER CHECK (priority_rank > 0),
    min_weekly_minutes INTEGER NOT NULL DEFAULT 0 CHECK (min_weekly_minutes >= 0),
    target_weekly_minutes INTEGER CHECK (target_weekly_minutes >= 0),
    max_weekly_minutes INTEGER CHECK (max_weekly_minutes >= 0),
    proficiency_framework TEXT,
    proficiency_version TEXT,
    proficiency_level TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (learner_id, language_code),
    CONSTRAINT learner_languages_unique_active_rank UNIQUE (learner_id, priority_rank) DEFERRABLE INITIALLY IMMEDIATE,
    CHECK ((mode = 'active') = (priority_rank IS NOT NULL)),
    CHECK (max_weekly_minutes IS NULL OR min_weekly_minutes <= max_weekly_minutes),
    CHECK (target_weekly_minutes IS NULL OR target_weekly_minutes >= min_weekly_minutes),
    CHECK (target_weekly_minutes IS NULL OR max_weekly_minutes IS NULL OR target_weekly_minutes <= max_weekly_minutes)
);

-- +goose Down
DROP TABLE learner_languages;
DROP TABLE languages;
DROP TABLE learners;
DROP TABLE user_sessions;
DROP TABLE users;
