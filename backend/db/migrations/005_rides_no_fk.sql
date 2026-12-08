-- Timetable re-imports TRUNCATE routes; a foreign key from rides blocks that (and CASCADE would delete crowd data).
ALTER TABLE rides DROP CONSTRAINT IF EXISTS rides_route_id_fkey;
