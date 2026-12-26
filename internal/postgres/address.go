package postgres

// CurrentReportIP is scoped by the caller's workspace/server lookup. Matching
// the sample timestamp also suppresses stale hints after an API rollback.
const CurrentReportIP = `CASE WHEN report_ip_at=(history->-1->>'time')::bigint
 AND report_ip_at BETWEEN (extract(epoch FROM clock_timestamp())*1000)::bigint-90000
 AND (extract(epoch FROM clock_timestamp())*1000)::bigint
 THEN host(report_ip) ELSE '' END`
