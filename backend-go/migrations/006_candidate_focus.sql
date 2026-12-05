ALTER TABLE candidate_topics ADD COLUMN focus_mode TEXT NOT NULL DEFAULT '';
UPDATE candidate_topics SET focus_mode = 'job' WHERE id NOT IN ('c1','c2','c3','c4','cm1') AND focus_mode = '';
