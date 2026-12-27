-- A negative timestamp records the reverted cutover without deleting history.
UPDATE overline.runtime SET value=-value WHERE key='radar_apex_since' AND value>0;
