-- The distinct stack frame filenames of an issue's events, newline-separated,
-- for the filename: issue search. Ingest writes it with the issue and fills it
-- for an older issue on that issue's next event; '' until then.
ALTER TABLE issues ADD COLUMN frame_filenames text NOT NULL DEFAULT '';

-- filename: matches a substring anywhere in a path, which only a trigram index
-- serves; culprit already has one (000009).
CREATE INDEX issues_frame_filenames_trgm_idx ON issues USING gin (frame_filenames gin_trgm_ops);
