-- Private imports stay hidden until all assets have been verified.
CREATE TABLE overline.admin_reports (
  slug text PRIMARY KEY CHECK (slug ~ '^[a-z0-9-]{1,64}$'),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 140),
  summary text NOT NULL CHECK (length(summary) BETWEEN 1 AND 400),
  category text NOT NULL CHECK (length(category) BETWEEN 1 AND 48),
  report_date date NOT NULL,
  published boolean NOT NULL DEFAULT false,
  document jsonb NOT NULL CHECK (jsonb_typeof(document) = 'object'
    AND jsonb_typeof(document->'sections') IS NOT DISTINCT FROM 'array'
    AND octet_length(document::text) < 1000000)
);

CREATE TABLE overline.admin_report_images (
  report text NOT NULL REFERENCES overline.admin_reports(slug) ON DELETE CASCADE,
  asset text NOT NULL CHECK (asset ~ '^[a-z0-9-]{1,64}$'),
  content bytea NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 3000000),
  PRIMARY KEY (report, asset)
);

REVOKE ALL ON overline.admin_reports, overline.admin_report_images FROM PUBLIC, overline_runtime;
GRANT SELECT ON overline.admin_reports, overline.admin_report_images TO overline_runtime;
