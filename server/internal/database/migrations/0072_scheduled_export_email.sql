-- Optional email recipient for scheduled exports.

ALTER TABLE scheduled_exports ADD COLUMN email CITEXT;
