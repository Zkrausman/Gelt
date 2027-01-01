package data

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestVintageCSVOriginalPositions(t *testing.T) {
	raw := []byte("\r\nid,label,value\r\n\nα,\"x\r\ny\"\"é\",終\r\nβ,,ok")
	want := VintageCSVReceipt{
		Schema: "gelt.vintage.csv.v1", Tier3Locked: true, Accepted: true,
		SourceBytes: 44, SourceSHA256: "549faf968a540c0acae723887ba24311a131e91fa767e075af4b525659d4970a",
		Records: []VintageCSVRecord{
			{2, 18, []VintageCSVPosition{{2, 1}, {2, 4}, {2, 10}}, nil},
			{19, 38, []VintageCSVPosition{{4, 1}, {4, 4}, {5, 8}}, nil},
			{38, 44, []VintageCSVPosition{{6, 1}, {6, 4}, {6, 5}}, nil},
		},
	}
	got := AuditVintageCSV(raw)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected receipt %+v", got)
	}
	if !bytes.Equal(raw[got.Records[1].ByteStart:got.Records[1].ByteEnd], []byte("α,\"x\r\ny\"\"é\",終\r\n")) {
		t.Fatal("wrong original multiline slice")
	}
	if normalized := AuditVintageCSV(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))); !normalized.Accepted ||
		normalized.SourceSHA256 == got.SourceSHA256 || normalized.Records[1].ByteEnd != 34 ||
		!reflect.DeepEqual(normalized.Records[1].Fields, got.Records[1].Fields) {
		t.Fatal("normalized offsets confused with original offsets")
	}
}

func TestVintageCSVRefusalPositions(t *testing.T) {
	for _, tc := range []struct {
		name, input, code string
		count             int
		last              VintageCSVRecord
	}{
		{"bare quote after multiline", "a,b,c\r\n\r\nx,\"α\r\ny\",bad\"secret\r\nrest,of,input", "INVALID_QUOTE", 2,
			VintageCSVRecord{9, 31, []VintageCSVPosition{{3, 1}, {3, 3}, {4, 4}}, &VintageCSVPosition{4, 7}}},
		{"unclosed first field", "a,b\r\n\r\n\"unterminated\r\né", "INVALID_QUOTE", 2,
			VintageCSVRecord{7, 24, []VintageCSVPosition{{3, 1}}, &VintageCSVPosition{4, 3}}},
		{"trailing text", "id,name\r\n1,\"π\"bad\r\n", "INVALID_QUOTE", 2,
			VintageCSVRecord{9, 20, []VintageCSVPosition{{2, 1}, {2, 3}}, &VintageCSVPosition{2, 6}}},
		{"malformed first row", "\"secret", "INVALID_QUOTE", 1,
			VintageCSVRecord{0, 7, []VintageCSVPosition{{1, 1}}, &VintageCSVPosition{1, 8}}},
		{"missing", "a,b\nfoo\nignored,ok", "FIELD_COUNT", 2,
			VintageCSVRecord{4, 8, []VintageCSVPosition{{2, 1}}, &VintageCSVPosition{2, 1}}},
		{"extra", "a,b\n\n1,2,3\n", "FIELD_COUNT", 2,
			VintageCSVRecord{5, 11, []VintageCSVPosition{{3, 1}, {3, 3}, {3, 5}}, &VintageCSVPosition{3, 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := AuditVintageCSV([]byte(tc.input))
			if got.Accepted || got.Refusal != tc.code || got.SourceBytes != int64(len(tc.input)) || len(got.Records) != tc.count ||
				!reflect.DeepEqual(got.Records[tc.count-1], tc.last) {
				t.Fatalf("wrong refusal %+v", got)
			}
			b, err := json.Marshal(got)
			if err != nil || bytes.Contains(b, []byte("secret")) || bytes.Contains(b, []byte("unterminated")) || bytes.Contains(b, []byte("ignored")) {
				t.Fatal("unsafe refusal")
			}
		})
	}
}

func TestVintageCSVBlankAndLongRecords(t *testing.T) {
	for _, input := range []string{"", "\r\n\n"} {
		got := AuditVintageCSV([]byte(input))
		if got.Accepted || got.Refusal != "EMPTY_CSV" || len(got.Records) != 0 || got.SourceBytes != int64(len(input)) {
			t.Fatal(got)
		}
	}
	// A space is a field. One logical row also crosses the CSV buffer.
	long := strings.Repeat("é", 3000)
	raw := []byte(" ,x\r\n" + long + ",\n\n")
	got := AuditVintageCSV(raw)
	if !got.Accepted || len(got.Records) != 2 || got.Records[1].ByteStart != 5 ||
		got.Records[1].ByteEnd != 6007 || got.Records[1].Fields[1] != (VintageCSVPosition{2, 6002}) {
		t.Fatal(got)
	}
}
