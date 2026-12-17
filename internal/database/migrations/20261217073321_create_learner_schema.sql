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

CREATE TABLE learning_paths (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    learner_id UUID NOT NULL REFERENCES learners(id),
    language_code TEXT NOT NULL REFERENCES languages(code),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    description TEXT,
    archived BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, learner_id, language_code)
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
    learning_path_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (learner_id, language_code),
    FOREIGN KEY (learning_path_id, learner_id, language_code) REFERENCES learning_paths(id, learner_id, language_code),
    CONSTRAINT learner_languages_unique_active_rank UNIQUE (learner_id, priority_rank) DEFERRABLE INITIALLY IMMEDIATE,
    CHECK ((mode = 'active') = (priority_rank IS NOT NULL)),
    CHECK (max_weekly_minutes IS NULL OR min_weekly_minutes <= max_weekly_minutes),
    CHECK (target_weekly_minutes IS NULL OR target_weekly_minutes >= min_weekly_minutes),
    CHECK (target_weekly_minutes IS NULL OR max_weekly_minutes IS NULL OR target_weekly_minutes <= max_weekly_minutes)
);

CREATE TABLE learning_nodes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    path_id UUID NOT NULL REFERENCES learning_paths(id),
    parent_id UUID,
    node_type TEXT NOT NULL CHECK (node_type IN ('course', 'phase', 'level', 'module', 'unit', 'lesson', 'exercise', 'revision', 'assessment', 'practical_task')),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    description TEXT,
    position INTEGER NOT NULL CHECK (position > 0),
    estimated_minutes INTEGER CHECK (estimated_minutes > 0),
    source_title TEXT,
    source_url TEXT,
    notes TEXT,
    skill_tags TEXT[] NOT NULL DEFAULT '{}',
    optional BOOLEAN NOT NULL DEFAULT false,
    repeatable BOOLEAN NOT NULL DEFAULT false,
    splittable BOOLEAN NOT NULL DEFAULT false,
    archived BOOLEAN NOT NULL DEFAULT false,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, path_id),
    FOREIGN KEY (parent_id, path_id) REFERENCES learning_nodes(id, path_id),
    CHECK ((node_type IN ('course', 'phase', 'level', 'module', 'unit')) = (estimated_minutes IS NULL)),
    CHECK (completed_at IS NULL OR node_type NOT IN ('course', 'phase', 'level', 'module', 'unit'))
);

CREATE TABLE learning_node_prerequisites (
    path_id UUID NOT NULL,
    node_id UUID NOT NULL,
    prerequisite_id UUID NOT NULL,
    PRIMARY KEY (node_id, prerequisite_id),
    FOREIGN KEY (node_id, path_id) REFERENCES learning_nodes(id, path_id),
    FOREIGN KEY (prerequisite_id, path_id) REFERENCES learning_nodes(id, path_id),
    CHECK (node_id <> prerequisite_id)
);

-- +goose Down
DROP TABLE learning_node_prerequisites;
DROP TABLE learning_nodes;
DROP TABLE learner_languages;
DROP TABLE learning_paths;
DROP TABLE languages;
DROP TABLE learners;
DROP TABLE user_sessions;
DROP TABLE users;
