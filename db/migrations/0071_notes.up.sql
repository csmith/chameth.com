CREATE TABLE notes (
    id INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    text TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    path VARCHAR UNIQUE NOT NULL
);

CREATE INDEX idx_notes_created_at ON notes(created_at);

CREATE OR REPLACE FUNCTION notes_set_path() RETURNS TRIGGER AS $$
BEGIN
    NEW.path := '/notes/' || NEW.id || '/';
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION notes_insert_path() RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO paths (path, content_type)
    VALUES (NEW.path, 'note');
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION notes_delete_path() RETURNS TRIGGER AS $$
BEGIN
    DELETE FROM paths WHERE path = OLD.path AND content_type = 'note';
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER notes_before_insert
    BEFORE INSERT ON notes
    FOR EACH ROW
    EXECUTE FUNCTION notes_set_path();

CREATE TRIGGER notes_after_insert
    AFTER INSERT ON notes
    FOR EACH ROW
    EXECUTE FUNCTION notes_insert_path();

CREATE TRIGGER notes_after_delete
    AFTER DELETE ON notes
    FOR EACH ROW
    EXECUTE FUNCTION notes_delete_path();
