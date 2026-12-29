# Sourced after the disposable cluster is ready. Both runners supply sql and password.
sql <<SQL
CREATE ROLE overline_runtime LOGIN PASSWORD '$password';
SQL
for migration in supabase/migrations/00[1-8]_*.sql; do sql < "$migration"; done
sed -n '/^GRANT USAGE ON SCHEMA overline TO overline_runtime;/,/^\$permissions\$;/p' supabase/pilot.sql | sql
sql < supabase/setup-migrator.sql
sql <<< "ALTER ROLE overline_migrator LOGIN PASSWORD '$password';"
