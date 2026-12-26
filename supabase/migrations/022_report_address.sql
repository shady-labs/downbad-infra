-- Latest accepted report only. No address history or public read surface.
ALTER TABLE overline.servers
  ADD COLUMN report_ip inet,
  ADD COLUMN report_ip_at bigint,
  ADD CONSTRAINT report_ip_pair CHECK ((report_ip IS NULL) = (report_ip_at IS NULL));
