-- model remains the authorization and pricing ID. Existing rows were served
-- under that ID and need no backfill when a later release renames a model.
ALTER TABLE requests ADD COLUMN public_model text;
