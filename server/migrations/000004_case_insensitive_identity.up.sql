ALTER TABLE users DROP CONSTRAINT unique_username;
ALTER TABLE users DROP CONSTRAINT unique_email;

-- named like the constraints they replace, so unique violations map to the same errors
CREATE UNIQUE INDEX unique_username ON users (lower(username));
CREATE UNIQUE INDEX unique_email    ON users (lower(email));
