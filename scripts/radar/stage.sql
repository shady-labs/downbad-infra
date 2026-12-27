-- Run once, after deploying the response-aware worker. Do not edit old IDs.
DO $stage$
DECLARE
  stamp bigint := floor(extract(epoch FROM clock_timestamp())*1000);
  capacity integer;
  pair record;
BEGIN
  SELECT coalesce(monitor_limit,CASE WHEN self_serve THEN 3 ELSE 100 END) INTO STRICT capacity
    FROM overline.workspaces WHERE slug='pilot' AND page_enabled FOR UPDATE;
  IF (SELECT count(*)+3 FROM overline.monitors WHERE workspace='pilot') > capacity OR
     EXISTS (SELECT FROM overline.runtime WHERE key='radar_apex_since') THEN
    RAISE EXCEPTION 'Check pilot capacity and prior cutover state';
  END IF;

  FOR pair IN SELECT * FROM (VALUES
    ('b45b2937-b6df-40b1-bbb0-cf9bd0bd71df','636cf9f7-1c07-47b4-9379-6b3b0258b158','/','gateway',true),
    ('58f6cecf-d2ac-4b04-9d24-1164c565fd47','fbc41ef0-c609-4cbb-8f62-e37531b01af1','/health','API',true),
    ('8768465d-6e42-411c-92c9-798c789300a3','d34cf0d1-0ec4-4428-adb3-50c5d8df4ca4','/status/pilot','status',false)
  ) AS t(old_id,new_id,path,suffix,on_page) LOOP
    IF EXISTS (SELECT FROM overline.subscriptions WHERE workspace='pilot' AND enabled AND (monitor IS NULL OR monitor=pair.old_id))
      OR EXISTS (SELECT FROM overline.email_rules WHERE workspace='pilot' AND enabled AND source='monitors' AND (monitor IS NULL OR monitor=pair.old_id))
      OR EXISTS (SELECT FROM overline.incidents WHERE workspace='pilot' AND monitor=pair.old_id AND resolved IS NULL)
      OR EXISTS (SELECT FROM overline.monitors WHERE workspace='pilot' AND (target='https://pninefive.xyz'||pair.path OR name='pninefive '||pair.suffix)) THEN
      RAISE EXCEPTION 'Unexpected alerts, incident or duplicate for %',pair.suffix;
    END IF;

    INSERT INTO overline.monitors (workspace,id,name,kind,target,period,timeout,slow,threshold,published,created,due)
      SELECT 'pilot',pair.new_id,'pninefive '||pair.suffix,'http','https://pninefive.xyz'||pair.path,
             period,timeout,slow,threshold,false,stamp,stamp
      FROM overline.monitors WHERE workspace='pilot' AND id=pair.old_id AND kind='http'
        AND target='https://overline-pilot.vercel.app'||pair.path AND name='down bad '||pair.suffix
        AND NOT paused AND region='iad1' AND published=pair.on_page FOR SHARE;
    IF NOT FOUND THEN
      RAISE EXCEPTION 'Original pilot identity changed for %',pair.suffix;
    END IF;
  END LOOP;
END
$stage$;
