package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func convertData(src string, t Target, out string) error {
	in, err := readTable(src)
	if err != nil {
		return err
	}
	switch t.Ext {
	case "json":
		return writeJSONTable(out, in)
	case "csv":
		return writeCSVTable(out, in, ',')
	case "tsv":
		return writeCSVTable(out, in, '\t')
	}
	return fmt.Errorf("no data converter for .%s", t.Ext)
}

type table struct {
	header []string
	rows   [][]string
}

const maxDataFileSize = 64 << 20 // 64 MiB

func readTable(src string) (table, error) {
	fi, err := os.Stat(src)
	if err != nil {
		return table{}, err
	}
	if fi.Size() > maxDataFileSize {
		return table{}, fmt.Errorf("file too large for data conversion: %s", humanSize(fi.Size()))
	}
	switch strings.ToLower(filepath.Ext(src)) {
	case ".json":
		return readJSONTable(src)
	case ".csv":
		return readCSVTable(src, ',')
	case ".tsv":
		return readCSVTable(src, '\t')
	}
	return table{}, fmt.Errorf("data conversion supports csv, tsv and json")
}

func readCSVTable(src string, comma rune) (table, error) {
	f, err := os.Open(src)
	if err != nil {
		return table{}, err
	}
	defer func() { _ = f.Close() }()
	r := csv.NewReader(f)
	r.Comma = comma
	r.FieldsPerRecord = -1
	all, err := r.ReadAll()
	if err != nil {
		return table{}, err
	}
	if len(all) == 0 {
		return table{}, nil
	}
	return table{header: all[0], rows: all[1:]}, nil
}

func readJSONTable(src string) (table, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return table{}, err
	}
	var objects []map[string]any
	if err := json.Unmarshal(b, &objects); err == nil {
		keys := map[string]bool{}
		for _, o := range objects {
			for k := range o {
				keys[k] = true
			}
		}
		header := make([]string, 0, len(keys))
		for k := range keys {
			header = append(header, k)
		}
		sort.Strings(header)
		rows := make([][]string, 0, len(objects))
		for _, o := range objects {
			row := make([]string, len(header))
			for i, k := range header {
				row[i] = jsonValue(o[k])
			}
			rows = append(rows, row)
		}
		return table{header: header, rows: rows}, nil
	}
	var arrays [][]any
	if err := json.Unmarshal(b, &arrays); err != nil {
		return table{}, fmt.Errorf("json must be an array of objects or arrays")
	}
	width := 0
	for _, a := range arrays {
		if len(a) > width {
			width = len(a)
		}
	}
	header := make([]string, width)
	for i := range header {
		header[i] = fmt.Sprintf("col%d", i+1)
	}
	rows := make([][]string, 0, len(arrays))
	for _, a := range arrays {
		row := make([]string, width)
		for i := range row {
			if i < len(a) {
				row[i] = jsonValue(a[i])
			}
		}
		rows = append(rows, row)
	}
	return table{header: header, rows: rows}, nil
}

func jsonValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func writeCSVTable(out string, t table, comma rune) error {
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w := csv.NewWriter(f)
	w.Comma = comma
	if len(t.header) > 0 {
		if err := w.Write(t.header); err != nil {
			return err
		}
	}
	for _, row := range t.rows {
		if err := w.Write(row); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func writeJSONTable(out string, t table) error {
	objects := make([]map[string]string, 0, len(t.rows))
	for _, row := range t.rows {
		o := make(map[string]string, len(t.header))
		for i, k := range t.header {
			if i < len(row) {
				o[k] = row[i]
			}
		}
		objects = append(objects, o)
	}
	b, err := json.MarshalIndent(objects, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(out, b, 0o644)
}
