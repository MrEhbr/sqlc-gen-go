package golang

import (
	"testing"

	"github.com/sqlc-dev/plugin-sdk-go/plugin"
	"github.com/sqlc-dev/sqlc-gen-go/internal/opts"
)

func parseTestOptions(t *testing.T, req *plugin.GenerateRequest, options string) *opts.Options {
	t.Helper()
	req.PluginOptions = []byte(options)
	parsed, err := opts.Parse(req)
	if err != nil {
		t.Fatalf("opts.Parse() error = %v", err)
	}
	return parsed
}

func TestGoType(t *testing.T) {
	const pgx = `{"package": "db", "sql_package": "pgx/v5"}`
	const stdlib = `{"package": "db"}`
	tests := []struct {
		name    string
		engine  string
		options string
		dbType  string
		notNull bool
		want    string
	}{
		{name: "pgx xid8", engine: "postgresql", options: pgx, dbType: "xid8", notNull: true, want: "pgtype.Uint64"},
		{name: "pgx timestamp", engine: "postgresql", options: pgx, dbType: "timestamp", notNull: true, want: "pgtype.Timestamp"},
		{name: "stdlib timestamp", engine: "postgresql", options: stdlib, dbType: "timestamp", notNull: true, want: "time.Time"},
		{name: "stdlib pg_catalog.json", engine: "postgresql", options: stdlib, dbType: "pg_catalog.json", notNull: true, want: "json.RawMessage"},
		{name: "stdlib pg_catalog.jsonb", engine: "postgresql", options: stdlib, dbType: "pg_catalog.jsonb", notNull: true, want: "json.RawMessage"},
		{name: "sqlite json", engine: "sqlite", options: stdlib, dbType: "json", notNull: true, want: "json.RawMessage"},
		{name: "sqlite jsonb", engine: "sqlite", options: stdlib, dbType: "jsonb", notNull: true, want: "json.RawMessage"},
		{name: "mysql cast unsigned", engine: "mysql", options: stdlib, dbType: "bigint unsigned", notNull: true, want: "int64"},
		{name: "mysql cast signed", engine: "mysql", options: stdlib, dbType: "bigint signed", notNull: true, want: "int64"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := &plugin.GenerateRequest{Settings: &plugin.Settings{Engine: tc.engine}, Catalog: &plugin.Catalog{DefaultSchema: "public"}}
			options := parseTestOptions(t, req, tc.options)
			col := &plugin.Column{Name: "c", NotNull: tc.notNull, Type: &plugin.Identifier{Name: tc.dbType}}
			if got := goType(req, options, col); got != tc.want {
				t.Errorf("goType() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGoType_NullEnum(t *testing.T) {
	tests := []struct {
		name    string
		options string
		want    string
	}{
		{name: "default", options: `{"package": "db", "sql_package": "pgx/v5"}`, want: "NullMood"},
		{name: "inherits null types option", options: `{"package": "db", "sql_package": "pgx/v5", "emit_pointers_for_null_types": true}`, want: "*Mood"},
		{name: "enabled for enums only", options: `{"package": "db", "sql_package": "pgx/v5", "emit_pointers_for_null_enum_types": true}`, want: "*Mood"},
		{name: "disabled for enums only", options: `{"package": "db", "sql_package": "pgx/v5", "emit_pointers_for_null_types": true, "emit_pointers_for_null_enum_types": false}`, want: "NullMood"},
		{name: "ignored by database/sql", options: `{"package": "db", "emit_pointers_for_null_enum_types": true}`, want: "NullMood"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := &plugin.GenerateRequest{
				Settings: &plugin.Settings{Engine: "postgresql"},
				Catalog: &plugin.Catalog{
					DefaultSchema: "public",
					Schemas:       []*plugin.Schema{{Name: "public", Enums: []*plugin.Enum{{Name: "mood", Vals: []string{"ok"}}}}},
				},
			}
			options := parseTestOptions(t, req, tc.options)
			col := &plugin.Column{Name: "mood", Type: &plugin.Identifier{Name: "mood"}}
			if got := goType(req, options, col); got != tc.want {
				t.Errorf("goType() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAddExtraGoStructTags_DBTypeOverride(t *testing.T) {
	req := &plugin.GenerateRequest{Settings: &plugin.Settings{Engine: "postgresql"}, Catalog: &plugin.Catalog{DefaultSchema: "public"}}
	options := parseTestOptions(t, req, `{"package": "db", "overrides": [{"db_type": "text", "go_struct_tag": "validate:\"required\""}]}`)
	tests := []struct {
		name   string
		dbType string
		want   string
	}{
		{name: "matching type", dbType: "text", want: "required"},
		{name: "other type", dbType: "uuid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tags := map[string]string{}
			col := &plugin.Column{Name: "c", NotNull: true, Type: &plugin.Identifier{Name: tc.dbType}, Table: &plugin.Identifier{Name: "t"}}
			addExtraGoStructTags(tags, req, options, col)
			if got := tags["validate"]; got != tc.want {
				t.Errorf("validate tag = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGoType_MySQLEnum(t *testing.T) {
	const single = `{"package": "db"}`
	const split = `{"package": "db", "output_models_package": "models", "models_package_import_path": "example.com/models"}`
	tests := []struct {
		name    string
		options string
		dbType  string
		notNull bool
		want    string
	}{
		{name: "single package", options: single, dbType: "users_mood", notNull: true, want: "UsersMood"},
		{name: "single package nullable", options: single, dbType: "users_mood", want: "NullUsersMood"},
		{name: "split package", options: split, dbType: "users_mood", notNull: true, want: "models.UsersMood"},
		{name: "split package nullable", options: split, dbType: "users_mood", want: "models.NullUsersMood"},
		{name: "split package other schema", options: split, dbType: "posts_state", notNull: true, want: "models.BlogPostsState"},
		{name: "split package other schema nullable", options: split, dbType: "posts_state", want: "models.NullBlogPostsState"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := &plugin.GenerateRequest{
				Settings: &plugin.Settings{Engine: "mysql"},
				Catalog: &plugin.Catalog{
					DefaultSchema: "public",
					Schemas: []*plugin.Schema{
						{Name: "public", Enums: []*plugin.Enum{{Name: "users_mood", Vals: []string{"ok"}}}},
						{Name: "blog", Enums: []*plugin.Enum{{Name: "posts_state", Vals: []string{"draft"}}}},
					},
				},
			}
			options := parseTestOptions(t, req, tc.options)
			col := &plugin.Column{Name: "c", NotNull: tc.notNull, Type: &plugin.Identifier{Name: tc.dbType}}
			if got := goType(req, options, col); got != tc.want {
				t.Errorf("goType() = %q, want %q", got, tc.want)
			}
		})
	}
}
