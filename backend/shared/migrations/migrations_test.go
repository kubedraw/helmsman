package migrations

import (
	"testing"
	"testing/fstest"
)

func TestMigrationFilesAndChecksums(t *testing.T) {
	migrations, err := load(scripts)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) != 11 {
		t.Fatalf("migration count=%d", len(migrations))
	}
	lf := fstest.MapFS{"sql/000001_test.sql": {Data: []byte("SELECT 1;\n")}}
	crlf := fstest.MapFS{"sql/000001_test.sql": {Data: []byte("SELECT 1;\r\n")}}
	first, _ := load(lf)
	second, _ := load(crlf)
	if first[0].checksum != second[0].checksum {
		t.Fatal("line endings changed the migration checksum")
	}
	for _, source := range []fstest.MapFS{
		{}, {"sql/000002_test.sql": {Data: []byte("SELECT 1;")}},
		{"sql/000001_test.sql": {Data: []byte("SELECT 1;")}, "sql/000003_gap.sql": {Data: []byte("SELECT 3;")}},
		{"sql/000001_test.sql": {Data: []byte("SELECT 1;")}, "sql/000001_duplicate.sql": {Data: []byte("SELECT 2;")}},
		{"sql/bad.sql": {Data: []byte("SELECT 1;")}},
		{"sql/000001_empty.sql": {Data: []byte(" \n")}},
	} {
		if _, err := load(source); err == nil {
			t.Fatal("invalid migration sequence accepted")
		}
	}
}
