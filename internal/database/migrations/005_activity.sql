-- A bounded live projection over the existing partial index. Ranking can
-- observe occupancy. The journal remains the only authority for a slot.
CREATE VIEW target_activity AS
  SELECT target, count(*) AS active
  FROM attempts WHERE state = 'sent' GROUP BY target;
