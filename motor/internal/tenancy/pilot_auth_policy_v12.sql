BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS saas_pilot_auth_policy (
  singleton INTEGER PRIMARY KEY CHECK(singleton=1),
  fingerprint TEXT NOT NULL CHECK(length(fingerprint)=0 OR length(fingerprint)=64)
);
COMMIT;
