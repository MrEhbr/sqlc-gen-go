package opts

import (
	"testing"

	"github.com/sqlc-dev/plugin-sdk-go/plugin"
)

func TestParseGlobalOptions(t *testing.T) {
	const override = `{"db_type": "uuid", "go_type": "github.com/google/uuid.UUID"}`

	parse := func(t *testing.T, global, block string) *Options {
		t.Helper()
		options, err := Parse(&plugin.GenerateRequest{
			GlobalOptions: []byte(global),
			PluginOptions: []byte(block),
		})
		if err != nil {
			t.Fatal(err)
		}
		return options
	}

	t.Run("block inherits global options", func(t *testing.T) {
		options := parse(t,
			`{"package": "db", "sql_package": "pgx/v5", "emit_json_tags": true, "output_db_file_name": "db/db.go"}`,
			`{"output_query_files_directory": "users/queries"}`)
		if options.Package != "db" || options.SqlPackage != "pgx/v5" || !options.EmitJsonTags ||
			options.OutputDbFileName != "db/db.go" || options.OutputQueryFilesDirectory != "users/queries" {
			t.Errorf("unexpected options: %+v", options)
		}
	})

	t.Run("no block options", func(t *testing.T) {
		if options := parse(t, `{"package": "db"}`, ""); options.Package != "db" {
			t.Errorf("Package = %q, want db", options.Package)
		}
	})

	t.Run("block wins over global", func(t *testing.T) {
		options := parse(t,
			`{"package": "db", "emit_json_tags": true, "query_parameter_limit": 3}`,
			`{"package": "users", "emit_json_tags": false, "query_parameter_limit": 0}`)
		if options.Package != "users" || options.EmitJsonTags || *options.QueryParameterLimit != 0 {
			t.Errorf("unexpected options: %+v", options)
		}
	})

	t.Run("overrides and renames of both are kept once", func(t *testing.T) {
		options := parse(t,
			`{"package": "db", "overrides": [`+override+`], "rename": {"a": "A"}}`,
			`{"overrides": [{"db_type": "date", "go_type": "time.Time"}], "rename": {"b": "B"}}`)
		if len(options.Overrides) != 2 || options.Overrides[0].DBType != "uuid" || options.Overrides[1].DBType != "date" {
			t.Errorf("unexpected overrides: %+v", options.Overrides)
		}
		if len(options.Rename) != 2 || options.Rename["a"] != "A" || options.Rename["b"] != "B" {
			t.Errorf("unexpected renames: %v", options.Rename)
		}
	})

	t.Run("global options are validated", func(t *testing.T) {
		_, err := Parse(&plugin.GenerateRequest{GlobalOptions: []byte(`{"package": "db", "sql_package": "nope"}`)})
		if err == nil {
			t.Error("expected an error for an unknown sql_package")
		}
	})
}
