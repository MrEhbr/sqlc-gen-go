package golang

import (
	"testing"

	"github.com/sqlc-dev/plugin-sdk-go/metadata"
	"github.com/sqlc-dev/sqlc-gen-go/internal/opts"
)

// In split-package mode an override may point at a type defined inside the
// models package itself. The models file must NOT import its own package
// (would be a cycle), but the queries file still needs the import.
func TestBuildImports_SkipsSelfImportOverrideInModelsFile(t *testing.T) {
	const modelsPath = "example.com/proj/internal/models"

	options := &opts.Options{
		ModelsPackageImportPath: modelsPath,
		OutputModelsPackage:     "models",
		Overrides: []opts.Override{
			{
				ShimOverride: &opts.ShimOverride{
					DbType: "uuid",
					GoType: &opts.ShimGoType{
						ImportPath: modelsPath,
						Package:    "models",
						TypeName:   "models.UUID",
					},
				},
			},
		},
	}
	uses := func(name string) bool { return name == "models.UUID" }

	t.Run("OutputFileModel skips self-import", func(t *testing.T) {
		_, pkg := buildImports(options, nil, OutputFileModel, uses)
		for spec := range pkg {
			if spec.Path == modelsPath {
				t.Fatalf("models file imported its own package %q (cycle): %+v", modelsPath, pkg)
			}
		}
	})

	t.Run("OutputFileQuery still emits the import", func(t *testing.T) {
		_, pkg := buildImports(options, nil, OutputFileQuery, uses)
		var found bool
		for spec := range pkg {
			if spec.Path == modelsPath {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("queries file did not import override package %q: %+v", modelsPath, pkg)
		}
	})
}

func TestBuildImports_ModelsPackage(t *testing.T) {
	const modelsPath = "example.com/proj/internal/models"
	options := &opts.Options{ModelsPackageImportPath: modelsPath, OutputModelsPackage: "models"}
	structOf := func(typ string) QueryValue {
		return QueryValue{Name: "i", Struct: &Struct{Name: "Row", Fields: []Field{{Name: "Mood", Type: typ}}}}
	}
	tests := []struct {
		name       string
		query      Query
		wantImport bool
	}{
		{name: "enum result", query: Query{Ret: QueryValue{Name: "mood", Typ: "models.Mood"}}, wantImport: true},
		{name: "pointer result", query: Query{Ret: QueryValue{Name: "mood", Typ: "*models.Mood"}}, wantImport: true},
		{name: "array result", query: Query{Ret: QueryValue{Name: "moods", Typ: "[]models.Mood"}}, wantImport: true},
		{name: "nested array result", query: Query{Ret: QueryValue{Name: "moods", Typ: "[][]models.Mood"}}, wantImport: true},
		{name: "array result field", query: Query{Ret: structOf("[]models.Mood")}, wantImport: true},
		{name: "pointer param", query: Query{Arg: QueryValue{Name: "mood", Typ: "*models.Mood"}}, wantImport: true},
		{name: "array param field", query: Query{Arg: structOf("[]models.Mood")}, wantImport: true},
		{name: "other type", query: Query{Ret: QueryValue{Name: "name", Typ: "[]string"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.query.Cmd = metadata.CmdOne
			_, pkg := buildImports(options, []Query{tc.query}, OutputFileQuery, func(string) bool { return false })
			if _, got := pkg[ImportSpec{Path: modelsPath}]; got != tc.wantImport {
				t.Errorf("models package imported = %v, want %v", got, tc.wantImport)
			}
		})
	}
}

func TestCopyfromImports_ModelsPackage(t *testing.T) {
	const modelsPath = "example.com/proj/internal/models"
	params := QueryValue{Name: "arg", Emit: true, Struct: &Struct{Name: "BulkParams", Fields: []Field{{Name: "Mood", Type: "models.Mood"}}}}
	tests := []struct {
		name       string
		options    opts.Options
		arg        QueryValue
		wantImport bool
	}{
		{name: "pgx params struct", options: opts.Options{SqlPackage: "pgx/v5"}, arg: params, wantImport: true},
		{name: "mysql params struct", options: opts.Options{SqlDriver: string(opts.SQLDriverGoSQLDriverMySQL)}, arg: params},
		{name: "mysql single param", options: opts.Options{SqlDriver: string(opts.SQLDriverGoSQLDriverMySQL)}, arg: QueryValue{Name: "mood", Typ: "models.Mood"}, wantImport: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.options.ModelsPackageImportPath = modelsPath
			tc.options.OutputModelsPackage = "models"
			i := &importer{Options: &tc.options, Queries: []Query{{Cmd: metadata.CmdCopyFrom, MethodName: "Bulk", Arg: tc.arg}}}
			got := false
			for _, spec := range i.copyfromImports().Dep {
				got = got || spec.Path == modelsPath
			}
			if got != tc.wantImport {
				t.Errorf("models package imported = %v, want %v", got, tc.wantImport)
			}
		})
	}
}
