-- How a comment's text is read (#3596): 'markdown' or 'plain'. An event written
-- before this, or by the release before beside this one, has none, and is read
-- as the page it was written on showed it: plain on an epic or a work item,
-- Markdown everywhere else.
ALTER TABLE portal_thread_events ADD COLUMN IF NOT EXISTS format TEXT;
