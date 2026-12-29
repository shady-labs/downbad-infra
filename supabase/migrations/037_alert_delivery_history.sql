-- A recipient change on an existing rule must not erase past deliveries.
-- The existing recipient FK and the new rule FK still cascade on deletion.
-- A queued notification also requires a current target, including on older
-- workers. Verification messages have no rule and keep the recipient FK.
ALTER TABLE overline.email_outbox
  ADD COLUMN queued_rule text GENERATED ALWAYS AS
    (CASE WHEN state='queued' THEN rule END) STORED,
  ADD CONSTRAINT email_outbox_rule_fk FOREIGN KEY (workspace,rule)
    REFERENCES overline.email_rules(workspace,id) ON DELETE CASCADE,
  ADD CONSTRAINT email_outbox_queued_target_fk FOREIGN KEY (workspace,queued_rule,recipient)
    REFERENCES overline.email_targets(workspace,rule,recipient) ON DELETE CASCADE,
  DROP CONSTRAINT email_outbox_workspace_rule_recipient_fkey;
