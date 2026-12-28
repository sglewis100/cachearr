-- Movies saved before credits, ratings and collections were kept get their details again.
UPDATE movies SET refreshed_at = 0;
