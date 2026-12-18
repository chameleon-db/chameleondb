-- A nullable edge closes a two-table cycle after both tables exist.
CREATE TABLE teams (id BIGINT PRIMARY KEY, lead_id BIGINT);
CREATE TABLE members (
    id BIGINT PRIMARY KEY,
    team_id BIGINT NOT NULL REFERENCES teams(id) ON DELETE CASCADE
);
ALTER TABLE teams ADD CONSTRAINT teams_lead_id_fkey FOREIGN KEY (lead_id) REFERENCES members(id);
