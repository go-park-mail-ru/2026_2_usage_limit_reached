package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

type databaseDelta struct {
	Hit       int64 `json:"blks_hit"`
	Read      int64 `json:"blks_read"`
	Deadlocks int64 `json:"deadlocks"`
	TempBytes int64 `json:"temp_bytes"`
	TempFiles int64 `json:"temp_files"`
	Commit    int64 `json:"xact_commit"`
	Rollback  int64 `json:"xact_rollback"`
	Size      struct {
		Before int64 `json:"before"`
		After  int64 `json:"after"`
	} `json:"size_bytes"`
}

type queryDelta struct {
	Query     string  `json:"query"`
	Calls     int64   `json:"calls"`
	Total     float64 `json:"total_exec_time"`
	Mean      float64 `json:"mean_exec_time_ms"`
	Hit       int64   `json:"shared_blks_hit"`
	Read      int64   `json:"shared_blks_read"`
	TempRead  int64   `json:"temp_blks_read"`
	TempWrite int64   `json:"temp_blks_written"`
}

type dbDelta struct {
	Database databaseDelta `json:"database"`
	Queries  []queryDelta  `json:"queries"`
}

type explain struct {
	Planning  float64 `json:"Planning Time"`
	Execution float64 `json:"Execution Time"`
	Plan      struct {
		NodeType string `json:"Node Type"`
		Rows     int64  `json:"Actual Rows"`
		Hit      int64  `json:"Shared Hit Blocks"`
		Read     int64  `json:"Shared Read Blocks"`
	} `json:"Plan"`
}

func excerpt(query string) string {
	s := []rune(strings.Join(strings.Fields(query), " "))
	if len(s) > 85 {
		s = append(s[:85], '…')
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(s), "|", "\\|"), "`", "'")
}

func dbReport(src, dst string, steps []loadtest.Summary, md *strings.Builder) error {
	md.WriteString("\n## PostgreSQL\n\n| Ступень | Коммиты | Откаты | Deadlock | Буферы hit / read | Temp, байт | Temp files | Размер БД, МиБ до / после |\n|---|---:|---:|---:|---:|---:|---:|---:|\n")
	deltas := make([]dbDelta, len(steps))
	for i := range steps {
		folder := fmt.Sprintf("step-%02d", i+1)
		from, to := filepath.Join(src, folder), filepath.Join(dst, folder)
		if err := os.MkdirAll(to, 0755); err != nil {
			return err
		}
		delta, err := readJSON[dbDelta](filepath.Join(from, "db-delta.json"))
		if err != nil {
			return err
		}
		if err = copyFiles(from, to, "db-delta.json", "summary.json"); err != nil {
			return err
		}
		deltas[i] = delta
		db := delta.Database
		fmt.Fprintf(md, "| %d | %d | %d | %d | %d / %d | %d | %d | %.2f / %.2f |\n", i+1, db.Commit, db.Rollback, db.Deadlocks, db.Hit, db.Read, db.TempBytes, db.TempFiles,
			float64(db.Size.Before)/(1<<20), float64(db.Size.After)/(1<<20))
	}

	for i, delta := range deltas {
		folder := fmt.Sprintf("step-%02d", i+1)
		fmt.Fprintf(md, "\n### Ступень %d: запросы с наибольшим суммарным временем\n\n[Полная статистика запросов, таблиц и индексов](%s/db-delta.json) · [Результаты Vegeta](%s/summary.json)\n\n", i+1, folder, folder)
		md.WriteString("| Запрос (начало) | Вызовы | Всего, мс | В среднем, мс | Блоки hit / read | Temp read / write |\n|---|---:|---:|---:|---:|---:|\n")
		sort.SliceStable(delta.Queries, func(i, j int) bool { return delta.Queries[i].Total > delta.Queries[j].Total })
		for _, q := range delta.Queries[:min(5, len(delta.Queries))] {
			fmt.Fprintf(md, "| `%s` | %d | %.3f | %.3f | %d / %d | %d / %d |\n", excerpt(q.Query), q.Calls, q.Total, q.Mean, q.Hit, q.Read, q.TempRead, q.TempWrite)
		}
	}

	errors, err := readJSON[map[string]int](filepath.Join(src, "db-errors.json"))
	if err != nil {
		return err
	}
	count := 0
	for _, n := range errors {
		count += n
	}
	fmt.Fprintf(md, "\nОшибок PostgreSQL по SQLSTATE в логах: %d. [Разбивка ошибок](db-errors.json). Откаты транзакций учитываются отдельно.\n", count)
	return nil
}

func scenarioReport(src, dst string) ([]loadtest.Summary, error) {
	steps, err := readJSON[[]loadtest.Summary](filepath.Join(src, "steps.json"))
	if err != nil {
		return nil, err
	}
	span, err := readJSON[intervals](filepath.Join(src, "intervals.json"))
	if err != nil {
		return nil, err
	}
	if len(steps) == 0 || !(span.Start < span.LoadStart && span.LoadStart < span.LoadEnd && span.LoadEnd < span.End) {
		return nil, fmt.Errorf("invalid measurement intervals")
	}
	for _, step := range steps {
		if step.RequestCount <= 0 || step.Started >= step.Ended || step.Started < span.Start || step.Ended > span.End {
			return nil, fmt.Errorf("invalid benchmark step")
		}
	}

	if err = os.MkdirAll(dst, 0755); err != nil {
		return nil, err
	}
	if err = copyFiles(src, dst, "steps.json", "intervals.json", "db-errors.json", "postgres-settings.json"); err != nil {
		return nil, err
	}

	var md strings.Builder
	fmt.Fprintf(&md, "%s\n# %s / %s\n\n[К сводному отчёту](../../README.md)\n\n", reportMarker, filepath.Base(filepath.Dir(src)), filepath.Base(src))
	md.WriteString("| Ступень | RPS план / факт | Успешные / всего | p50, мс | p95, мс | p99, мс | Время, с |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for i, s := range steps {
		fmt.Fprintf(&md, "| %d | %d / %.2f | %d / %d | %.2f | %.2f | %.2f | %.2f |\n", i+1, s.RequestedRPS, s.ActualRPS, s.Successful, s.RequestCount, s.P50MS, s.P95MS, s.P99MS, s.ElapsedSeconds)
	}

	if filepath.Base(src) == "write" {
		if err = copyFiles(src, dst, "post-check.json"); err != nil {
			return nil, err
		}
		check, err := readJSON[struct {
			Expected int `json:"expected"`
			Rows     int `json:"rows"`
		}](filepath.Join(src, "post-check.json"))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&md, "\nЗаписано постов: %d из %d. [Проверка количества, пропусков и дубликатов](post-check.json).\n", check.Rows, check.Expected)
	} else {
		if err = copyFiles(src, dst, "feed-check-before.json", "feed-check-after.json", "explain.json"); err != nil {
			return nil, err
		}
		plans, err := readJSON[[]explain](filepath.Join(src, "explain.json"))
		if err != nil || len(plans) == 0 {
			return nil, fmt.Errorf("invalid EXPLAIN: %s", src)
		}
		plan := plans[0]
		fmt.Fprintf(&md, "\nПроверка выдачи: [до](feed-check-before.json), [после](feed-check-after.json).\n\n[EXPLAIN (ANALYZE, BUFFERS)](explain.json): планирование %.3f мс, выполнение %.3f мс, верхний узел %s, строк %d, shared hit/read %d/%d. План получен отдельно после замера.\n",
			plan.Planning, plan.Execution, plan.Plan.NodeType, plan.Plan.Rows, plan.Plan.Hit, plan.Plan.Read)
	}

	if err = dbReport(src, dst, steps, &md); err != nil {
		return nil, err
	}
	if err = metricReport(src, dst, span, steps, &md); err != nil {
		return nil, err
	}
	return steps, os.WriteFile(filepath.Join(dst, "README.md"), []byte(md.String()), 0644)
}
