-- Optional machine specs on embeddable widgets. Off by default, so existing
-- widgets keep publishing exactly what they did. Additive only. The table's
-- existing grants to overline_runtime already cover the new column.
ALTER TABLE overline.server_widgets ADD COLUMN specs boolean NOT NULL DEFAULT false;
