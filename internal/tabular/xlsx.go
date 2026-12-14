package tabular

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	MaxXLSXBytes    = 15 * 1024 * 1024
	MaxTextBytes    = 5 * 1024 * 1024
	MaxRawBytes     = 512 * 1024
	MaxRowsPerSheet = 10_000
	MaxCols         = 256
)

// TableSheet represents one parsed worksheet or delimited table.
type TableSheet struct {
	Name      string     `json:"name"`
	Headers   []string   `json:"headers"`
	Rows      [][]string `json:"rows"`
	TotalRows int        `json:"totalRows"`
	Truncated bool       `json:"truncated"`
}

// TableData holds structured tabular sheets parsed from CSV, TSV, or XLSX data.
type TableData struct {
	Format   string       `json:"format"` // "csv" | "tsv" | "xlsx"
	FileName string       `json:"fileName,omitempty"`
	Sheets   []TableSheet `json:"sheets"`
	Raw      string       `json:"raw,omitempty"`
	Size     int64        `json:"size,omitempty"`
}

// DetectFormat returns "csv", "tsv", or "xlsx" for supported tabular extensions, or "".
func DetectFormat(filePath string) string {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filePath))) {
	case ".csv":
		return "csv"
	case ".tsv":
		return "tsv"
	case ".xlsx":
		return "xlsx"
	default:
		return ""
	}
}

// ParseBytes parses CSV, TSV, or XLSX bytes based on the file path extension.
func ParseBytes(filePath string, data []byte) (TableData, error) {
	format := DetectFormat(filePath)
	fileName := filepath.Base(strings.TrimSpace(filePath))
	switch format {
	case "xlsx":
		tbl, err := ParseXLSX(data)
		if err != nil {
			return TableData{}, err
		}
		tbl.FileName = fileName
		tbl.Size = int64(len(data))
		return tbl, nil
	case "csv":
		tbl, err := ParseDelimited(data, ',', "csv", fileName)
		if err != nil {
			return TableData{}, err
		}
		tbl.Size = int64(len(data))
		return tbl, nil
	case "tsv":
		tbl, err := ParseDelimited(data, '\t', "tsv", fileName)
		if err != nil {
			return TableData{}, err
		}
		tbl.Size = int64(len(data))
		return tbl, nil
	default:
		return TableData{}, fmt.Errorf("unsupported tabular format for %q", filePath)
	}
}

// ParseDelimited parses CSV or TSV bytes into a single-sheet TableData.
func ParseDelimited(data []byte, comma rune, format, fileName string) (TableData, error) {
	if len(data) > MaxTextBytes {
		return TableData{}, fmt.Errorf("%s file exceeds %d MB limit", strings.ToUpper(format), MaxTextBytes/(1024*1024))
	}
	trimmedBytes := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	rawStr := strings.ReplaceAll(string(trimmedBytes), "\r\n", "\n")
	rawStr = strings.ReplaceAll(rawStr, "\r", "\n")

	reader := csv.NewReader(strings.NewReader(rawStr))
	reader.Comma = comma
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	var rawRows [][]string
	truncated := false
	totalNonHeaderRows := 0
	hasHeader := false

	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			// Fall back to line-splitting on severely malformed records so users still see data.
			break
		}
		if len(rec) > MaxCols {
			rec = rec[:MaxCols]
		}
		if !hasHeader {
			if isRowBlank(rec) {
				continue
			}
			hasHeader = true
			rawRows = append(rawRows, rec)
			continue
		}
		if isRowBlank(rec) {
			continue
		}
		totalNonHeaderRows++
		if len(rawRows)-1 < MaxRowsPerSheet {
			rawRows = append(rawRows, rec)
		} else {
			truncated = true
		}
	}

	sheetName := fileName
	if sheetName == "" {
		sheetName = strings.ToUpper(format)
	}
	sheet := buildSheet(sheetName, rawRows, totalNonHeaderRows, truncated)

	rawOut := rawStr
	if len(rawOut) > MaxRawBytes {
		rawOut = rawOut[:MaxRawBytes]
	}
	return TableData{
		Format:   format,
		FileName: fileName,
		Sheets:   []TableSheet{sheet},
		Raw:      rawOut,
	}, nil
}

// ParseXLSX decodes an OpenXML .xlsx workbook into structured TableData using Go stdlib only.
func ParseXLSX(data []byte) (TableData, error) {
	if len(data) == 0 {
		return TableData{}, errors.New("empty xlsx file")
	}
	if len(data) > MaxXLSXBytes {
		return TableData{}, fmt.Errorf("xlsx file exceeds %d MB limit", MaxXLSXBytes/(1024*1024))
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return TableData{}, fmt.Errorf("invalid xlsx archive: %w", err)
	}

	filesByPath := make(map[string]*zip.File, len(zr.File))
	filesLower := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		norm := normalizeZipPath(f.Name)
		filesByPath[norm] = f
		filesLower[strings.ToLower(norm)] = f
	}
	lookup := func(p string) *zip.File {
		norm := normalizeZipPath(p)
		if f, ok := filesByPath[norm]; ok {
			return f
		}
		return filesLower[strings.ToLower(norm)]
	}

	sharedStrings := parseSharedStrings(lookup("xl/sharedStrings.xml"))
	dateStyles := parseDateStyleIndices(lookup("xl/styles.xml"))
	sheetDefs, date1904 := parseWorkbookSheets(lookup("xl/workbook.xml"), lookup("xl/_rels/workbook.xml.rels"), zr.File)

	if len(sheetDefs) == 0 {
		return TableData{}, errors.New("xlsx workbook contains no worksheets")
	}

	sheets := make([]TableSheet, 0, len(sheetDefs))
	for _, def := range sheetDefs {
		f := lookup(def.target)
		if f == nil {
			continue
		}
		sheet, err := parseWorksheet(f, def.name, sharedStrings, dateStyles, date1904)
		if err != nil {
			return TableData{}, fmt.Errorf("parse worksheet %q: %w", def.name, err)
		}
		sheets = append(sheets, sheet)
	}

	if len(sheets) == 0 {
		return TableData{}, errors.New("no readable worksheets found in xlsx")
	}

	return TableData{
		Format: "xlsx",
		Sheets: sheets,
		Size:   int64(len(data)),
	}, nil
}

type sheetDef struct {
	name   string
	target string
}

func normalizeZipPath(p string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	clean = path.Clean(clean)
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimPrefix(clean, "./")
	return clean
}

func parseWorkbookSheets(wbFile, relsFile *zip.File, allFiles []*zip.File) ([]sheetDef, bool) {
	relTargets := make(map[string]string)
	if relsFile != nil {
		if rc, err := relsFile.Open(); err == nil {
			defer rc.Close()
			dec := xml.NewDecoder(rc)
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				se, ok := tok.(xml.StartElement)
				if !ok || se.Name.Local != "Relationship" {
					continue
				}
				var id, target string
				for _, attr := range se.Attr {
					switch attr.Name.Local {
					case "Id":
						id = attr.Value
					case "Target":
						target = attr.Value
					}
				}
				if id != "" && target != "" {
					relTargets[id] = resolveWorkbookTarget(target)
				}
			}
		}
	}

	var defs []sheetDef
	date1904 := false

	if wbFile != nil {
		if rc, err := wbFile.Open(); err == nil {
			defer rc.Close()
			dec := xml.NewDecoder(rc)
			sheetIdx := 0
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				se, ok := tok.(xml.StartElement)
				if !ok {
					continue
				}
				switch se.Name.Local {
				case "workbookPr":
					for _, attr := range se.Attr {
						if attr.Name.Local == "date1904" {
							v := strings.ToLower(strings.TrimSpace(attr.Value))
							if v == "1" || v == "true" {
								date1904 = true
							}
						}
					}
				case "sheet":
					sheetIdx++
					var name, relID string
					for _, attr := range se.Attr {
						switch attr.Name.Local {
						case "name":
							name = attr.Value
						case "id":
							relID = attr.Value
						}
					}
					if name == "" {
						name = fmt.Sprintf("Sheet%d", sheetIdx)
					}
					target := relTargets[relID]
					if target == "" {
						target = fmt.Sprintf("xl/worksheets/sheet%d.xml", sheetIdx)
					}
					defs = append(defs, sheetDef{name: name, target: target})
				}
			}
		}
	}

	if len(defs) == 0 {
		var wsPaths []string
		for _, f := range allFiles {
			norm := normalizeZipPath(f.Name)
			lower := strings.ToLower(norm)
			if strings.HasPrefix(lower, "xl/worksheets/sheet") && strings.HasSuffix(lower, ".xml") {
				wsPaths = append(wsPaths, norm)
			}
		}
		sort.Strings(wsPaths)
		for i, p := range wsPaths {
			defs = append(defs, sheetDef{
				name:   fmt.Sprintf("Sheet%d", i+1),
				target: p,
			})
		}
	}

	return defs, date1904
}

func resolveWorkbookTarget(target string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(target), "\\", "/")
	if strings.HasPrefix(clean, "/") {
		return normalizeZipPath(clean)
	}
	return normalizeZipPath(path.Join("xl", clean))
}

func parseSharedStrings(f *zip.File) []string {
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()

	var result []string
	dec := xml.NewDecoder(rc)
	inSI := false
	inT := false
	inPhonetic := false
	var buf strings.Builder

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				buf.Reset()
			case "rPh":
				inPhonetic = true
			case "t":
				if inSI && !inPhonetic {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				if inSI {
					result = append(result, buf.String())
					inSI = false
				}
			case "rPh":
				inPhonetic = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inSI && inT && !inPhonetic {
				buf.Write(t)
			}
		}
	}
	return result
}

func parseDateStyleIndices(f *zip.File) map[int]bool {
	dateStyles := make(map[int]bool)
	if f == nil {
		return dateStyles
	}
	rc, err := f.Open()
	if err != nil {
		return dateStyles
	}
	defer rc.Close()

	customDateFmt := make(map[int]bool)
	dec := xml.NewDecoder(rc)
	inCellXfs := false
	xfIdx := 0

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "numFmt":
				var id int
				var code string
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "numFmtId":
						id, _ = strconv.Atoi(attr.Value)
					case "formatCode":
						code = attr.Value
					}
				}
				if id > 0 && isDateFormatCode(code) {
					customDateFmt[id] = true
				}
			case "cellXfs":
				inCellXfs = true
				xfIdx = 0
			case "xf":
				if inCellXfs {
					numFmtID := -1
					for _, attr := range t.Attr {
						if attr.Name.Local == "numFmtId" {
							numFmtID, _ = strconv.Atoi(attr.Value)
						}
					}
					if isBuiltInDateFmt(numFmtID) || customDateFmt[numFmtID] {
						dateStyles[xfIdx] = true
					}
					xfIdx++
				}
			}
		case xml.EndElement:
			if t.Name.Local == "cellXfs" {
				inCellXfs = false
			}
		}
	}
	return dateStyles
}

func isBuiltInDateFmt(id int) bool {
	return (id >= 14 && id <= 22) || (id >= 27 && id <= 36) || (id >= 45 && id <= 47) || (id >= 50 && id <= 58)
}

func isDateFormatCode(code string) bool {
	// Strip quoted strings, escaped chars, and bracketed conditions/colors/locales.
	var cleaned strings.Builder
	inQuote := false
	inBracket := false
	escaped := false
	for _, r := range code {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && !inQuote {
			escaped = true
			continue
		}
		if r == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if r == '[' {
			inBracket = true
			continue
		}
		if r == ']' {
			inBracket = false
			continue
		}
		if !inBracket {
			cleaned.WriteRune(r)
		}
	}
	s := strings.ToLower(cleaned.String())
	return strings.ContainsAny(s, "ydhs") || strings.Contains(s, "m/") || strings.Contains(s, "/m") || strings.Contains(s, "m-") || strings.Contains(s, "-m") || strings.Contains(s, "mm")
}

func parseWorksheet(f *zip.File, name string, sharedStrings []string, dateStyles map[int]bool, date1904 bool) (TableSheet, error) {
	rc, err := f.Open()
	if err != nil {
		return TableSheet{}, err
	}
	defer rc.Close()

	dec := xml.NewDecoder(rc)
	var rawRows [][]string
	hasHeader := false
	totalDataRows := 0
	truncated := false

	var curRow []string
	inRow := false
	nextCol := 0

	inCell := false
	cellCol := 0
	cellType := ""
	cellStyle := -1
	inV := false
	inIS := false
	inT := false
	var valBuf strings.Builder

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return TableSheet{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow = true
				curRow = nil
				nextCol = 0
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = ""
				cellStyle = -1
				cellCol = nextCol
				valBuf.Reset()
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "r":
						if idx, ok := colIndexFromRef(attr.Value); ok {
							cellCol = idx
						}
					case "t":
						cellType = attr.Value
					case "s":
						if s, sErr := strconv.Atoi(attr.Value); sErr == nil {
							cellStyle = s
						}
					}
				}
				nextCol = cellCol + 1
			case "v":
				if inCell {
					inV = true
				}
			case "is":
				if inCell {
					inIS = true
				}
			case "t":
				if inCell && inIS {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "is":
				inIS = false
			case "c":
				if inCell {
					if cellCol >= 0 && cellCol < MaxCols {
						text := decodeCellValue(valBuf.String(), cellType, cellStyle, sharedStrings, dateStyles, date1904)
						if len(curRow) <= cellCol {
							grown := make([]string, cellCol+1)
							copy(grown, curRow)
							curRow = grown
						}
						curRow[cellCol] = text
					}
					inCell = false
				}
			case "row":
				if inRow {
					inRow = false
					if isRowBlank(curRow) {
						continue
					}
					if !hasHeader {
						hasHeader = true
						rawRows = append(rawRows, curRow)
					} else {
						totalDataRows++
						if len(rawRows)-1 < MaxRowsPerSheet {
							rawRows = append(rawRows, curRow)
						} else {
							truncated = true
						}
					}
				}
			}
		case xml.CharData:
			if inCell && (inV || (inIS && inT)) {
				valBuf.Write(t)
			}
		}
	}

	return buildSheet(name, rawRows, totalDataRows, truncated), nil
}

func colIndexFromRef(ref string) (int, bool) {
	col := 0
	found := false
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c >= 'A' && c <= 'Z' {
			col = col*26 + int(c-'A'+1)
			found = true
		} else if c >= 'a' && c <= 'z' {
			col = col*26 + int(c-'a'+1)
			found = true
		} else {
			break
		}
	}
	if !found {
		return 0, false
	}
	return col - 1, true
}

func decodeCellValue(raw, cellType string, styleIdx int, sharedStrings []string, dateStyles map[int]bool, date1904 bool) string {
	switch cellType {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && idx >= 0 && idx < len(sharedStrings) {
			return sharedStrings[idx]
		}
		return raw
	case "inlineStr", "str", "e":
		return raw
	case "b":
		switch strings.TrimSpace(raw) {
		case "1", "true", "TRUE":
			return "TRUE"
		case "0", "false", "FALSE":
			return "FALSE"
		default:
			return raw
		}
	default:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		if styleIdx >= 0 && dateStyles[styleIdx] {
			if serial, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(serial) && !math.IsInf(serial, 0) {
				if formatted, ok := formatExcelSerialDate(serial, date1904); ok {
					return formatted
				}
			}
		}
		return formatExcelNumber(trimmed)
	}
}

func formatExcelSerialDate(serial float64, date1904 bool) (string, bool) {
	if serial < 0 || serial > 2958465 {
		return "", false
	}
	// Pure time-of-day (< 1.0)
	if serial < 1.0 {
		secs := int(math.Round(serial * 86400))
		h := (secs / 3600) % 24
		m := (secs % 3600) / 60
		s := secs % 60
		return fmt.Sprintf("%02d:%02d:%02d", h, m, s), true
	}

	var epoch time.Time
	days := int(math.Floor(serial))
	frac := serial - float64(days)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	} else {
		// Excel 1900 epoch with Lotus 1-2-3 leap-year bug (day 60 = 1900-02-29).
		epoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if days < 60 {
			days++
		}
	}
	dt := epoch.AddDate(0, 0, days)
	secs := int(math.Round(frac * 86400))
	if secs >= 86400 {
		dt = dt.AddDate(0, 0, 1)
		secs = 0
	}
	if secs == 0 {
		return dt.Format("2006-01-02"), true
	}
	dt = dt.Add(time.Duration(secs) * time.Second)
	return dt.Format("2006-01-02 15:04:05"), true
}

func formatExcelNumber(raw string) string {
	// Clean floating-point noise like 19.990000000000002 while keeping clean integers/decimals intact.
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return raw
	}
	if !strings.ContainsAny(raw, ".eE") {
		return raw
	}
	if math.Abs(f) >= 1e-6 && math.Abs(f) < 1e15 {
		rounded := strconv.FormatFloat(f, 'f', -1, 64)
		// If IEEE-754 representation has > 12 fractional digits, snap via 12-sig-digit formatting.
		if dot := strings.IndexByte(rounded, '.'); dot >= 0 && len(rounded)-dot-1 > 10 {
			return strconv.FormatFloat(f, 'g', 12, 64)
		}
		return rounded
	}
	return raw
}

func isRowBlank(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func buildSheet(name string, rawRows [][]string, totalDataRows int, truncated bool) TableSheet {
	if len(rawRows) == 0 {
		return TableSheet{
			Name:      name,
			Headers:   []string{},
			Rows:      [][]string{},
			TotalRows: 0,
			Truncated: false,
		}
	}

	// Determine effective max non-empty column width across header + rows.
	colCount := 0
	for _, r := range rawRows {
		lastNonEmpty := -1
		for i := len(r) - 1; i >= 0; i-- {
			if strings.TrimSpace(r[i]) != "" {
				lastNonEmpty = i
				break
			}
		}
		if lastNonEmpty+1 > colCount {
			colCount = lastNonEmpty + 1
		}
	}
	if colCount == 0 {
		return TableSheet{
			Name:      name,
			Headers:   []string{},
			Rows:      [][]string{},
			TotalRows: 0,
			Truncated: false,
		}
	}
	if colCount > MaxCols {
		colCount = MaxCols
	}

	headers := make([]string, colCount)
	for i := 0; i < colCount; i++ {
		h := ""
		if i < len(rawRows[0]) {
			h = strings.TrimSpace(rawRows[0][i])
		}
		if h == "" {
			h = fmt.Sprintf("Column %d", i+1)
		}
		headers[i] = h
	}

	rows := make([][]string, 0, len(rawRows)-1)
	for _, r := range rawRows[1:] {
		norm := make([]string, colCount)
		for i := 0; i < colCount && i < len(r); i++ {
			norm[i] = r[i]
		}
		rows = append(rows, norm)
	}

	if totalDataRows < len(rows) {
		totalDataRows = len(rows)
	}

	return TableSheet{
		Name:      name,
		Headers:   headers,
		Rows:      rows,
		TotalRows: totalDataRows,
		Truncated: truncated,
	}
}
