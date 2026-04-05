CREATE TABLE users (
    id UUID PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    registered_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE rooms (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT NULL,
    capacity INTEGER NULL CHECK (capacity >= 0),
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE schedules (
    room_id UUID PRIMARY KEY REFERENCES rooms (id) ON DELETE CASCADE,
    weekdays TEXT NOT NULL,
    start_minute INTEGER NOT NULL CHECK (start_minute >= 0 AND start_minute < 1440),
    end_minute INTEGER NOT NULL CHECK (end_minute > 0 AND end_minute <= 1440),
    created_at TIMESTAMPTZ NOT NULL,
    CHECK (start_minute < end_minute)
);

CREATE TABLE slots (
    id UUID PRIMARY KEY,
    room_id UUID NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CHECK (ends_at > starts_at),
    UNIQUE (room_id, starts_at)
);

CREATE TABLE bookings (
    id UUID PRIMARY KEY,
    slot_id UUID NOT NULL REFERENCES slots (id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    status TEXT NOT NULL CHECK (status IN ('active', 'cancelled')),
    conference_link TEXT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    cancelled_at TIMESTAMPTZ NULL
);

CREATE UNIQUE INDEX bookings_active_slot_uidx
    ON bookings (slot_id)
    WHERE status = 'active';

CREATE INDEX slots_room_starts_at_idx ON slots (room_id, starts_at);
CREATE INDEX bookings_user_id_idx ON bookings (user_id);
CREATE INDEX bookings_slot_status_idx ON bookings (slot_id, status);
