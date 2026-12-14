-- Запускать через psql --single-transaction --set=ON_ERROR_STOP=1.
-- Блокировка защищает от двух одновременных запусков seed.
SELECT pg_advisory_xact_lock(2026, 1214);

CREATE TABLE IF NOT EXISTS public.demo_seed_history (
    version text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);

SELECT EXISTS (
    SELECT 1 FROM public.demo_seed_history WHERE version = '001_demo'
) AS demo_applied \gset

\if :demo_applied
    \echo 'Демоданные 001_demo уже загружены; пропускаем SQL.'
\else
    \ir data/001_demo.sql
    INSERT INTO public.demo_seed_history (version) VALUES ('001_demo');
\endif
