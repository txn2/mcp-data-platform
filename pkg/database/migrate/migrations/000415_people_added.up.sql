-- An endpoint is told the contact of a program's key as its caller's address
-- unless the address is a person's (#3421), so every replica learns of a new
-- person at once.
CREATE TRIGGER users_people_added AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION people_changed_notify();
