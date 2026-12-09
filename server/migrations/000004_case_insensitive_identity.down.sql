DROP INDEX unique_username;
DROP INDEX unique_email;

ALTER TABLE users ADD CONSTRAINT unique_email    UNIQUE (email);
ALTER TABLE users ADD CONSTRAINT unique_username UNIQUE (username);
