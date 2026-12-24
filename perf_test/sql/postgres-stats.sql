-- Снимок накопительных счётчиков, без сброса статистики.
SELECT json_build_object(
    'captured_at', clock_timestamp(),
    'block_size', current_setting('block_size')::integer,
    'database', (
        SELECT row_to_json(d) FROM (
            SELECT stats_reset, xact_commit, xact_rollback, blks_hit, blks_read,
                   temp_files, temp_bytes, deadlocks,
                   pg_database_size(current_database()) AS size_bytes
            FROM pg_stat_database WHERE datname = current_database()
        ) d
    ),
    'statement_info', (SELECT row_to_json(i) FROM pg_stat_statements_info i),
    'queries', COALESCE((
        SELECT json_agg(q) FROM (
            SELECT userid, queryid::text, toplevel, query, calls, total_exec_time,
                   shared_blks_hit, shared_blks_read, shared_blks_dirtied,
                   shared_blks_written, temp_blks_read, temp_blks_written
            FROM pg_stat_statements
            WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
              AND userid = (SELECT oid FROM pg_roles WHERE rolname = 'perf')
        ) q
    ), '[]'::json),
    'tables', COALESCE((
        SELECT json_agg(t) FROM (
            SELECT schemaname, relname, seq_scan, idx_scan,
                   pg_table_size(relid) AS table_bytes,
                   pg_indexes_size(relid) AS indexes_bytes
            FROM pg_stat_user_tables
        ) t
    ), '[]'::json),
    'indexes', COALESCE((
        SELECT json_agg(i) FROM (
            SELECT schemaname, relname, indexrelname, idx_scan,
                   pg_relation_size(indexrelid) AS size_bytes
            FROM pg_stat_user_indexes
        ) i
    ), '[]'::json)
);
