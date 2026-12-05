-- Attendance imports may come from a CSV file rather than a registered device.

ALTER TABLE biometric_punches ALTER COLUMN device_id DROP NOT NULL;
