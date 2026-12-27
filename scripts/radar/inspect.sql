-- Read only. Return known public slugs and aggregate counts, never targets,
-- emails, webhook URLs, raw payloads or names from arbitrary monitors.
WITH pairs(slug,old_id,new_id,path,suffix) AS (VALUES
 ('down-bad','b45b2937-b6df-40b1-bbb0-cf9bd0bd71df','636cf9f7-1c07-47b4-9379-6b3b0258b158','/','gateway'),
 ('api','58f6cecf-d2ac-4b04-9d24-1164c565fd47','fbc41ef0-c609-4cbb-8f62-e37531b01af1','/health','API'),
 ('status','8768465d-6e42-411c-92c9-798c789300a3','d34cf0d1-0ec4-4428-adb3-50c5d8df4ca4','/status/pilot','status')
)
SELECT p.slug,v.series,m.name=v.prefix||p.suffix AND m.target=v.base||p.path AND m.kind='http' AS exact,
 m.published,m.paused,m.period,m.state,m.failures,m.region,to_timestamp(m.checked/1000.) AS checked,
 (SELECT json_agg(c) FROM (SELECT to_timestamp(time/1000.) AS sampled,probe_region,http_status,state,detail='HTTP 200 (radar verified)' AS verified
  FROM overline.checks WHERE workspace='pilot' AND monitor=v.id ORDER BY time DESC LIMIT 2) c) AS recent,
 (SELECT count(*) FROM overline.incidents WHERE workspace='pilot' AND monitor=v.id AND resolved IS NULL) AS open_incidents,
 (SELECT count(*) FROM overline.incidents WHERE workspace='pilot' AND monitor=v.id) AS incidents,
 (SELECT count(*) FROM overline.subscriptions WHERE workspace='pilot' AND enabled AND (monitor IS NULL OR monitor=v.id)) AS webhooks,
 (SELECT count(*) FROM overline.email_rules WHERE workspace='pilot' AND enabled AND source='monitors' AND (monitor IS NULL OR monitor=v.id)) AS emails,
 (SELECT count(*) FROM overline.monitor_servers WHERE workspace='pilot' AND monitor=v.id) AS servers,
 (SELECT to_timestamp(abs(value)/1000.) FROM overline.runtime WHERE key='radar_apex_since') AS last_cutover,
 (SELECT value>0 FROM overline.runtime WHERE key='radar_apex_since') AS apex_active
FROM pairs p CROSS JOIN LATERAL (VALUES
 ('original',p.old_id,'down bad ','https://overline-pilot.vercel.app'),
 ('apex',p.new_id,'pninefive ','https://pninefive.xyz')) v(series,id,prefix,base)
LEFT JOIN overline.monitors m ON m.workspace='pilot' AND m.id=v.id ORDER BY 1,2;
