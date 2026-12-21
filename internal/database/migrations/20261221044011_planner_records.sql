-- +goose Up
ALTER TABLE learners ADD COLUMN study_tracking_started_on DATE;

CREATE TABLE weekly_availability (
    learner_id UUID NOT NULL REFERENCES learners(id),
    week_start DATE NOT NULL CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    time_zone TEXT NOT NULL,
    windows JSONB NOT NULL CHECK (jsonb_typeof(windows) = 'array'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (learner_id, week_start)
);

CREATE TABLE plans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    learner_id UUID NOT NULL REFERENCES learners(id),
    week_start DATE NOT NULL CHECK (EXTRACT(ISODOW FROM week_start) = 1),
    status TEXT NOT NULL CHECK (status IN ('draft', 'published', 'superseded')),
    snapshot JSONB NOT NULL,
    result JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ,
    UNIQUE (id, learner_id)
);
CREATE UNIQUE INDEX plans_one_published_week ON plans (learner_id, week_start) WHERE status = 'published';

CREATE TABLE planned_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id UUID NOT NULL,
    learner_id UUID NOT NULL REFERENCES learners(id),
    language_code TEXT NOT NULL REFERENCES languages(code),
    activity_id UUID NOT NULL REFERENCES learning_nodes(id),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL CHECK (ends_at > starts_at),
    study_date DATE NOT NULL,
    FOREIGN KEY (plan_id, learner_id) REFERENCES plans(id, learner_id),
    UNIQUE (id, learner_id, language_code)
);

CREATE TABLE actual_study_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    learner_id UUID NOT NULL REFERENCES learners(id),
    request_id UUID NOT NULL,
    request_hash BYTEA NOT NULL,
    language_code TEXT NOT NULL REFERENCES languages(code),
    planned_session_id UUID,
    study_date DATE NOT NULL,
    time_zone TEXT NOT NULL,
    minutes INTEGER NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (learner_id, request_id),
    FOREIGN KEY (learner_id, language_code) REFERENCES learner_languages(learner_id, language_code),
    FOREIGN KEY (planned_session_id, learner_id, language_code) REFERENCES planned_sessions(id, learner_id, language_code)
);

-- +goose Down
DROP TABLE actual_study_sessions;
DROP TABLE planned_sessions;
DROP TABLE plans;
DROP TABLE weekly_availability;
ALTER TABLE learners DROP COLUMN study_tracking_started_on;
