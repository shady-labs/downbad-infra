-- Change only radar selection. Keep both sets of checks intact for rollback.
DO $activate$
DECLARE
  stamp bigint := floor(extract(epoch FROM clock_timestamp())*1000);
  pair record;
  current_check overline.monitors%ROWTYPE;
BEGIN
  PERFORM FROM overline.workspaces WHERE slug='pilot' AND page_enabled FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'Pilot page unavailable'; END IF;

  FOR pair IN SELECT * FROM (VALUES
    ('636cf9f7-1c07-47b4-9379-6b3b0258b158','/','gateway'),
    ('fbc41ef0-c609-4cbb-8f62-e37531b01af1','/health','API'),
    ('d34cf0d1-0ec4-4428-adb3-50c5d8df4ca4','/status/pilot','status')
  ) AS t(id,path,suffix) LOOP
    SELECT * INTO STRICT current_check FROM overline.monitors WHERE workspace='pilot' AND id=pair.id
      AND kind='http' AND name='pninefive '||pair.suffix AND target='https://pninefive.xyz'||pair.path
      AND NOT paused AND NOT published AND region='iad1' AND state='operational'
      AND coverage_gap IS NULL AND failures=0 AND checked BETWEEN stamp-period*1000-90000 AND stamp FOR SHARE;

    IF EXISTS (SELECT FROM overline.subscriptions WHERE workspace='pilot' AND enabled AND (monitor IS NULL OR monitor=pair.id))
      OR EXISTS (SELECT FROM overline.email_rules WHERE workspace='pilot' AND enabled AND source='monitors' AND (monitor IS NULL OR monitor=pair.id))
      OR EXISTS (SELECT FROM overline.incidents WHERE workspace='pilot' AND monitor=pair.id AND resolved IS NULL) THEN
      RAISE EXCEPTION 'Check alerts and incidents for %',pair.suffix;
    END IF;

    IF NOT (SELECT count(*) FILTER (WHERE probe_region='iad1' AND http_status=200 AND state='operational'
                       AND detail='HTTP 200 (radar verified)')=2 AND max(time)=current_check.checked AND min(time)<max(time)
      FROM (SELECT * FROM overline.checks WHERE workspace='pilot' AND monitor=pair.id
        AND time>=stamp-2*current_check.period*1000-90000 ORDER BY time DESC LIMIT 2) c) THEN
      RAISE EXCEPTION 'Need two recent verified checks for %',pair.suffix;
    END IF;
  END LOOP;
  INSERT INTO overline.runtime(key,value) VALUES ('radar_apex_since',stamp)
    ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE overline.runtime.value<0;
  IF NOT FOUND THEN RAISE EXCEPTION 'Already active'; END IF;
END
$activate$;
