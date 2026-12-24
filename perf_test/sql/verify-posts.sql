SELECT COALESCE(json_agg(p ORDER BY title), '[]'::json)
FROM (SELECT id, title, status, search_text <> '' AS searchable FROM post) p;
