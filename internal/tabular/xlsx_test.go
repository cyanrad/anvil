package tabular

import (
	"archive/zip"
	"bytes"
	"testing"
)

// buildTestXLSX constructs a minimal valid OOXML .xlsx archive in memory for testing.
func buildTestXLSX(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestParseXLSXMultiSheetAndCellTypes(t *testing.T) {
	xlsxBytes := buildTestXLSX(t, map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Metrics" sheetId="1" r:id="rId1"/>
    <sheet name="Summary" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="5" uniqueCount="5">
  <si><t>Metric</t></si>
  <si><t>Amount</t></si>
  <si><t>Date</t></si>
  <si><t>Active</t></si>
  <si><r><t>Retail </t></r><r><t>Revenue</t></r></si>
</sst>`,
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <numFmts count="1">
    <numFmt numFmtId="164" formatCode="yyyy-mm-dd"/>
  </numFmts>
  <cellXfs count="3">
    <xf numFmtId="0"/>
    <xf numFmtId="14"/>
    <xf numFmtId="164"/>
  </cellXfs>
</styleSheet>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="s"><v>0</v></c>
      <c r="B1" t="s"><v>1</v></c>
      <c r="C1" t="s"><v>2</v></c>
      <c r="D1" t="s"><v>3</v></c>
    </row>
    <row r="2">
      <c r="A2" t="s"><v>4</v></c>
      <c r="B2"><v>1250.5</v></c>
      <c r="C2" s="1"><v>45321</v></c>
      <c r="D2" t="b"><v>1</v></c>
    </row>
    <row r="3">
      <c r="A3" t="inlineStr"><is><t>Auction Fee</t></is></c>
      <c r="C3" s="2"><v>45322.5</v></c>
      <c r="D3" t="b"><v>0</v></c>
    </row>
  </sheetData>
</worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1">
      <c r="A1" t="inlineStr"><is><t>Key</t></is></c>
      <c r="B1" t="inlineStr"><is><t>Value</t></is></c>
    </row>
    <row r="2">
      <c r="A2" t="inlineStr"><is><t>Total</t></is></c>
      <c r="B2" t="str"><v>1250.5</v></c>
    </row>
  </sheetData>
</worksheet>`,
	})

	tbl, err := ParseXLSX(xlsxBytes)
	if err != nil {
		t.Fatalf("ParseXLSX failed: %v", err)
	}
	if tbl.Format != "xlsx" {
		t.Fatalf("expected format xlsx, got %q", tbl.Format)
	}
	if len(tbl.Sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(tbl.Sheets))
	}

	s1 := tbl.Sheets[0]
	if s1.Name != "Metrics" {
		t.Fatalf("expected sheet1 name Metrics, got %q", s1.Name)
	}
	if len(s1.Headers) != 4 || s1.Headers[0] != "Metric" || s1.Headers[3] != "Active" {
		t.Fatalf("unexpected headers: %+v", s1.Headers)
	}
	if len(s1.Rows) != 2 {
		t.Fatalf("expected 2 data rows, got %d", len(s1.Rows))
	}
	if s1.Rows[0][0] != "Retail Revenue" || s1.Rows[0][1] != "1250.5" || s1.Rows[0][2] != "2024-01-30" || s1.Rows[0][3] != "TRUE" {
		t.Fatalf("unexpected row 0: %+v", s1.Rows[0])
	}
	// Row 1 skipped B3 (sparse cell) so B3 should be empty string and C3 aligned at index 2.
	if s1.Rows[1][0] != "Auction Fee" || s1.Rows[1][1] != "" || s1.Rows[1][2] != "2024-01-31 12:00:00" || s1.Rows[1][3] != "FALSE" {
		t.Fatalf("unexpected row 1: %+v", s1.Rows[1])
	}

	s2 := tbl.Sheets[1]
	if s2.Name != "Summary" || len(s2.Rows) != 1 || s2.Rows[0][0] != "Total" || s2.Rows[0][1] != "1250.5" {
		t.Fatalf("unexpected sheet 2: %+v", s2)
	}
}

func TestParseDelimitedCSVAndTSV(t *testing.T) {
	csvData := "\xef\xbb\xbfname,notes,score\r\n\"Alice, Jr.\",\"says \"\"hi\"\"\",98.5\r\nBob,plain,42\r\n"
	tbl, err := ParseBytes("scores.csv", []byte(csvData))
	if err != nil {
		t.Fatalf("ParseBytes csv: %v", err)
	}
	if tbl.Format != "csv" || len(tbl.Sheets) != 1 {
		t.Fatalf("unexpected csv table: %+v", tbl)
	}
	s := tbl.Sheets[0]
	if len(s.Headers) != 3 || s.Headers[0] != "name" || s.Rows[0][0] != "Alice, Jr." || s.Rows[0][1] != `says "hi"` {
		t.Fatalf("unexpected csv rows: %+v", s)
	}

	tsvData := "col_a\tcol_b\nfoo|bar\t123\nbaz\t456\n"
	tsvTbl, err := ParseBytes("metrics.tsv", []byte(tsvData))
	if err != nil {
		t.Fatalf("ParseBytes tsv: %v", err)
	}
	if tsvTbl.Format != "tsv" || len(tsvTbl.Sheets[0].Rows) != 2 || tsvTbl.Sheets[0].Rows[0][0] != "foo|bar" {
		t.Fatalf("unexpected tsv table: %+v", tsvTbl)
	}
}

func TestColIndexFromRef(t *testing.T) {
	cases := map[string]int{
		"A1":   0,
		"Z10":  25,
		"AA1":  26,
		"AB42": 27,
		"AZ3":  51,
	}
	for ref, want := range cases {
		got, ok := colIndexFromRef(ref)
		if !ok || got != want {
			t.Errorf("colIndexFromRef(%q) = (%d, %v), want (%d, true)", ref, got, ok, want)
		}
	}
}
