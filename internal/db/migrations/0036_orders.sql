-- How other sites number a show's episodes, as JSON, with when each site was last asked.
CREATE TABLE other_orders (
  show_id TEXT PRIMARY KEY REFERENCES shows(id) ON DELETE CASCADE,
  data    TEXT NOT NULL
) STRICT;
