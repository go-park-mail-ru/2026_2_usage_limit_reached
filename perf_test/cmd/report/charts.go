package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/perf_test/internal/loadtest"
)

type metricInterval struct {
	Samples int      `json:"samples"`
	Mean    *float64 `json:"mean"`
	Max     *float64 `json:"max"`
}

type metricStats struct {
	Labels map[string]string `json:"labels"`
	Before *float64          `json:"before"`
	After  *float64          `json:"after"`
	During metricInterval    `json:"during"`
	Steps  []metricInterval  `json:"steps"`
}

type metricSeries struct {
	Metric map[string]string   `json:"metric"`
	Values [][]json.RawMessage `json:"values"`
}

type metricTarget struct {
	Legend  string         `json:"legend"`
	Series  []metricSeries `json:"series"`
	Summary []metricStats  `json:"summary"`
}

type metricPanel struct {
	Title   string         `json:"title"`
	Targets []metricTarget `json:"targets"`
}

type metricUnit struct {
	Label string
	Scale float64
}

var units = map[int]metricUnit{
	1: {"запросов/с", 1}, 2: {"мс", 1000},
	3: {"%", 1}, 4: {"% одного ядра", 1},
	5: {"МиБ", 1.0 / (1 << 20)}, 6: {"МиБ", 1.0 / (1 << 20)},
	7: {"%", 1}, 8: {"операций/с", 1}, 9: {"МиБ/с", 1.0 / (1 << 20)}, 10: {"мс", 1},
	11: {"соединений", 1}, 12: {"соединений", 1}, 13: {"операций/с", 1}, 14: {"up (0/1)", 1},
}

var colors = []string{"#2563eb", "#dc2626", "#059669", "#7c3aed", "#b45309", "#0891b2", "#db2777", "#475569", "#65a30d", "#9333ea", "#0f766e", "#c2410c"}
var placeholder = regexp.MustCompile(`\{\{([^}]+)\}\}`)

func legend(format string, labels map[string]string) string {
	return placeholder.ReplaceAllStringFunc(format, func(match string) string {
		key := placeholder.FindStringSubmatch(match)[1]
		if value := labels[key]; value != "" {
			return value
		}
		return "—"
	})
}

type point struct {
	Time, Value float64
	Valid       bool
}

type curve struct {
	Label  string
	Points []point
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func curves(panel metricPanel, unit metricUnit, span intervals) []curve {
	var result []curve
	for _, target := range panel.Targets {
		for _, series := range target.Series {
			c := curve{Label: legend(target.Legend, series.Metric)}
			for _, row := range series.Values {
				var t float64
				var raw string
				if len(row) != 2 || json.Unmarshal(row[0], &t) != nil || !finite(t) || t < span.Start || t > span.End {
					continue
				}
				if json.Unmarshal(row[1], &raw) != nil {
					c.Points = append(c.Points, point{Time: t})
					continue
				}
				n, err := strconv.ParseFloat(raw, 64)
				n *= unit.Scale
				c.Points = append(c.Points, point{t, n, err == nil && finite(n)})
			}
			result = append(result, c)
		}
	}
	return result
}

func renderSVG(panel metricPanel, unit metricUnit, span intervals, steps []loadtest.Summary) ([]byte, bool) {
	series := curves(panel, unit, span)
	maximum := 0.0
	found := false
	for _, c := range series {
		for _, p := range c.Points {
			if p.Valid {
				maximum = max(maximum, p.Value)
				found = true
			}
		}
	}
	if maximum == 0 {
		maximum = 1
	} else {
		maximum *= 1.1
	}

	const left, right, top, bottom = 85.0, 965.0, 72.0, 340.0
	height := 425 + 24*((len(series)+2)/3)
	x := func(t float64) float64 { return left + (t-span.Start)/(span.End-span.Start)*(right-left) }
	y := func(v float64) float64 { return bottom - v/maximum*(bottom-top) }
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="%d" viewBox="0 0 1000 %d" role="img"><title>%s</title>`+"\n", height, height, html.EscapeString(panel.Title))
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="white"/><g font-family="Arial, sans-serif" font-size="13" fill="#172033">`+"\n")
	fmt.Fprintf(&b, `<text x="24" y="29" font-size="20" font-weight="bold">%s</text><text x="85" y="53">%s</text>`+"\n", html.EscapeString(panel.Title), html.EscapeString(unit.Label))

	for i, step := range steps {
		start := x(max(step.Started, span.Start))
		end := x(min(step.Ended, span.End))
		if start >= end {
			continue
		}
		fmt.Fprintf(&b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#dbeafe" opacity="0.55"/><text x="%.2f" y="65" text-anchor="middle" font-size="11">%d: %d RPS</text>`+"\n", start, top, end-start, bottom-top, (start+end)/2, i+1, step.RequestedRPS)
	}

	for i := 0; i <= 5; i++ {
		v := maximum * float64(i) / 5
		py := y(v)
		fmt.Fprintf(&b, `<line x1="%.2f" x2="%.2f" y1="%.2f" y2="%.2f" stroke="#e2e8f0"/><text x="77" y="%.2f" text-anchor="end">%.3g</text>`+"\n", left, right, py, py, py+4, v)
		t := (span.End - span.Start) * float64(i) / 5
		px := x(span.Start + t)
		fmt.Fprintf(&b, `<text x="%.2f" y="362" text-anchor="middle">%.0f</text>`+"\n", px, t)
	}
	fmt.Fprintf(&b, `<path d="M %.2f %.2f V %.2f H %.2f" fill="none" stroke="#64748b"/><text x="525" y="389" text-anchor="middle">Время от начала наблюдения, с</text>`+"\n", left, top, bottom, right)

	for i, c := range series {
		color := colors[i%len(colors)]
		var path strings.Builder
		previous := point{}
		for _, p := range c.Points {
			if !p.Valid {
				previous.Valid = false
				continue
			}
			px, py := x(p.Time), y(p.Value)
			if !previous.Valid || p.Time-previous.Time > 15 {
				fmt.Fprintf(&path, "M%.2f %.2f", px, py)
				fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="2" fill="%s"/>`, px, py, color)
			} else {
				fmt.Fprintf(&path, "L%.2f %.2f", px, py)
			}
			previous = p
		}
		fmt.Fprintf(&b, `<path d="%s" stroke="%s" stroke-width="1.8" fill="none"/>`+"\n", path.String(), color)
		lx, ly := 30+(i%3)*325, 424+(i/3)*24
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="15" height="3" fill="%s"/><text x="%d" y="%d">%s</text>`+"\n", lx, ly-5, color, lx+22, ly, html.EscapeString(c.Label))
	}
	if !found {
		b.WriteString(`<text x="525" y="205" text-anchor="middle">Нет конечных значений</text>`)
	}
	b.WriteString("</g></svg>\n")
	return []byte(b.String()), found
}

func scaled(v *float64, unit metricUnit) string {
	if v == nil || !finite(*v*unit.Scale) {
		return ""
	}
	return strconv.FormatFloat(*v*unit.Scale, 'g', -1, 64)
}

func metricReport(src, dst string, span intervals, steps []loadtest.Summary, md *strings.Builder) (err error) {
	file, err := os.Create(filepath.Join(dst, "metrics-summary.csv"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	csvWriter := csv.NewWriter(file)
	if err = csvWriter.Write([]string{"metric", "series", "unit", "before", "after", "interval", "samples", "mean", "max"}); err != nil {
		return err
	}

	md.WriteString("\n## Метрики\n\n[Все средние, максимумы и число отсчётов по ступеням (CSV)](metrics-summary.csv). Голубые области на графиках — ступени нагрузки. Пропуски не заменяются нулями.\n\n")
	for id := 1; id <= 14; id++ {
		name := fmt.Sprintf("metric-%02d", id)
		panel, err := readJSON[metricPanel](filepath.Join(src, name+".json"))
		if err != nil {
			return err
		}
		unit := units[id]
		data, found := renderSVG(panel, unit, span, steps)
		if !found && id != 10 {
			return fmt.Errorf("%s: no finite samples", name)
		}
		if err = os.WriteFile(filepath.Join(dst, name+".svg"), data, 0644); err != nil {
			return err
		}
		fmt.Fprintf(md, "### %s\n\n![%s](%s.svg)\n\n", panel.Title, panel.Title, name)
		for _, target := range panel.Targets {
			for _, s := range target.Summary {
				if len(s.Steps) != len(steps) {
					return fmt.Errorf("%s: inconsistent step count", name)
				}
				write := func(interval string, stats metricInterval) error {
					return csvWriter.Write([]string{panel.Title, legend(target.Legend, s.Labels), unit.Label,
						scaled(s.Before, unit), scaled(s.After, unit), interval, strconv.Itoa(stats.Samples), scaled(stats.Mean, unit), scaled(stats.Max, unit)})
				}
				if err = write("load", s.During); err != nil {
					return err
				}
				for i, stats := range s.Steps {
					if err = write(strconv.Itoa(i+1), stats); err != nil {
						return err
					}
				}
			}
		}
	}
	csvWriter.Flush()
	return csvWriter.Error()
}
