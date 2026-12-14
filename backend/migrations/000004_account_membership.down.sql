BEGIN;

DROP TABLE membership_departments;
DROP TABLE membership_status_history;
DROP TABLE memberships;
DROP TABLE departments;
DROP TABLE account_profiles;
ALTER TABLE sessions DROP COLUMN authentication_method;

COMMIT;
