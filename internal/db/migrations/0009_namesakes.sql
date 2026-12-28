-- Look again soon at shows that share their name, to learn when the other ones ran.
UPDATE shows SET refreshed_at=0 WHERE json_array_length(data,'$.namesakes')>0;

-- A linked file whose name has its date was matched by that date, so another show's name says nothing against it.
UPDATE episode_copies SET score=score+15,
  points=(SELECT json_group_array(json(p.value)) FROM json_each(episode_copies.points) p WHERE json_extract(p.value,'$.value')<>'Another show has the same name')
WHERE title GLOB '*[12][0-9][0-9][0-9][ .-][01][0-9][ .-][0-3][0-9]*'
  AND EXISTS(SELECT 1 FROM json_each(episode_copies.points) p WHERE json_extract(p.value,'$.value')='Another show has the same name');
