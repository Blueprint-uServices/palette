package storage

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/blueprint-uservices/blueprint/plugins/golang/gogen"
	"github.com/blueprint-uservices/blueprint/plugins/memcached"
	"github.com/blueprint-uservices/blueprint/plugins/mongodb"
	"github.com/blueprint-uservices/blueprint/plugins/mysql"
	"github.com/blueprint-uservices/blueprint/plugins/redis"
	"github.com/blueprint-uservices/palette/plugins/palette/topology"
)

func nativeRealizers() map[string]Realizer {
	return map[string]Realizer{
		"redis":     {Interface: "Cache", Bind: redis.Container, Generate: cacheMethod},
		"memcached": {Interface: "Cache", Bind: memcached.Container, Generate: cacheMethod},
		"mongodb": {
			Interface: "NoSQLDatabase", Bind: mongodb.Container, Generate: mongoMethod,
			Modules: map[string]string{"go.mongodb.org/mongo-driver": "v1.15.0"},
		},
		"mysql": {Interface: "RelationalDB", Bind: mysql.Container, Generate: sqlMethod, Setup: mysqlSetup},
	}
}

func checkOperation(op topology.StorageOperation, systems ...string) error {
	if !slices.Contains(systems, op.System) {
		return fmt.Errorf("backend cannot realize a %s call", op.System)
	}
	switch op.Operation {
	case "read", "write", "update", "delete":
		return nil
	default:
		return fmt.Errorf("select a supported operation for %q", op.Operation)
	}
}

func cacheMethod(op topology.StorageOperation) (Method, error) {
	op.Operation = strings.ToLower(op.Operation)
	switch op.Operation {
	case "get":
		op.Operation = "read"
	case "put", "set":
		op.Operation = "write"
	}
	if err := checkOperation(op, "cache"); err != nil {
		return Method{}, err
	}
	args := struct{ Operation, KeyPrefix string }{Operation: op.Operation, KeyPrefix: op.Collection + ":"}
	body, err := gogen.ExecuteTemplate("PaletteCacheOperation", cacheOperationTemplate, args)
	return Method{Imports: []string{"crypto/sha256", "encoding/hex"}, Body: body}, err
}

func mongoMethod(op topology.StorageOperation) (Method, error) {
	op.Operation = strings.ToLower(op.Operation)
	switch op.Operation {
	case "findone":
		op.Operation = "read"
	case "insertone":
		op.Operation = "write"
	case "updateone":
		op.Operation = "update"
	case "deleteone":
		op.Operation = "delete"
	}
	if err := checkOperation(op, "nosql", "database"); err != nil {
		return Method{}, err
	}
	keyField, keyTag, err := mongoField(op.Key)
	if err != nil {
		return Method{}, err
	}
	args := mongoOperationArgs{
		Operation: op.Operation, Store: op.Store, Collection: op.Collection,
		KeyField: keyField, KeyTag: keyTag,
	}
	names := map[string]bool{keyField: true}
	for _, field := range valueFields(op) {
		name, tag, err := mongoField(field)
		if err != nil {
			return Method{}, err
		}
		if names[name] {
			return Method{}, fmt.Errorf("conflicting BSON field %q", name)
		}
		names[name] = true
		args.Fields = append(args.Fields, mongoFieldArgs{Name: name, Tag: tag})
	}
	args.ResultField = args.Fields[0].Name
	imports := []string{"encoding/hex"}
	if op.Operation != "write" {
		imports = append(imports, "go.mongodb.org/mongo-driver/bson")
	}
	body, err := gogen.ExecuteTemplate("PaletteMongoOperation", mongoOperationTemplate, args)
	return Method{Imports: imports, Body: body}, err
}

type mongoOperationArgs struct {
	Operation, Store, Collection  string
	KeyField, KeyTag, ResultField string
	Fields                        []mongoFieldArgs
}

type mongoFieldArgs struct {
	Name string
	Tag  string
}

func (f mongoFieldArgs) StructTag() string        { return bsonTag(f.Tag) }
func (a mongoOperationArgs) KeyStructTag() string { return bsonTag(a.KeyTag) }

func mongoField(name string) (field, tag string, err error) {
	if name == "_id" {
		return "ID", name, nil
	}
	if !sqlIdentifier.MatchString(name) {
		return "", "", fmt.Errorf("invalid BSON field %q", name)
	}
	field = strings.ToUpper(name[:1]) + name[1:]
	if field[0] == '_' {
		field = "Field" + field
	}
	return field, field, nil
}

func bsonTag(name string) string {
	return strconv.Quote("bson:" + strconv.Quote(name))
}

// Use the annotated columns when available and add a synthetic value otherwise.
func valueFields(op topology.StorageOperation) []string {
	fields := slices.Sorted(maps.Keys(op.Fields))
	fields = slices.DeleteFunc(fields, func(field string) bool { return field == op.Key })
	if len(fields) == 0 {
		field := "PaletteValue"
		if op.Key == field {
			field = "PalettePayload"
		}
		fields = append(fields, field)
	}
	return fields
}

var sqlIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func sqlMethod(op topology.StorageOperation) (Method, error) {
	op.Operation = strings.ToLower(op.Operation)
	switch op.Operation {
	case "query", "select":
		op.Operation = "read"
	case "insert":
		op.Operation = "write"
	}
	if err := checkOperation(op, "sql", "database"); err != nil {
		return Method{}, err
	}
	fields := valueFields(op)
	for _, name := range append([]string{op.Collection, op.Key}, fields...) {
		if !sqlIdentifier.MatchString(name) || len(name) > 64 {
			return Method{}, fmt.Errorf("invalid MySQL identifier %q", name)
		}
	}
	args := sqlOperationArgs{
		Operation: op.Operation, Table: quoteSQL(op.Collection), Key: quoteSQL(op.Key),
	}
	for _, field := range fields {
		args.Fields = append(args.Fields, quoteSQL(field))
	}
	query, err := gogen.ExecuteTemplate("PaletteSQLQuery", sqlQueryTemplate, args)
	if err != nil {
		return Method{}, err
	}
	args.Query = query
	body, err := gogen.ExecuteTemplate("PaletteSQLOperation", sqlOperationTemplate, args)
	return Method{Imports: []string{"crypto/sha256", "encoding/hex"}, Body: body}, err
}

type sqlOperationArgs struct {
	Operation, Table, Key, Query string
	Fields                       []string
}

func quoteSQL(name string) string { return "`" + name + "`" }

func mysqlSetup(operations []topology.StorageOperation) ([]string, error) {
	type tableSchema struct {
		key    string
		fields map[string]bool
	}
	tables := make(map[string]tableSchema)
	for _, op := range operations {
		table, ok := tables[op.Collection]
		if !ok {
			table = tableSchema{key: op.Key, fields: make(map[string]bool)}
			tables[op.Collection] = table
		}
		if table.key != op.Key {
			return nil, fmt.Errorf("conflicting key fields for table %q", op.Collection)
		}
		for _, field := range valueFields(op) {
			table.fields[field] = true
		}
	}
	var setup []string
	for _, name := range slices.Sorted(maps.Keys(tables)) {
		table := tables[name]
		args := sqlOperationArgs{Table: quoteSQL(name), Key: quoteSQL(table.key)}
		for _, field := range slices.Sorted(maps.Keys(table.fields)) {
			args.Fields = append(args.Fields, quoteSQL(field))
		}
		query, err := gogen.ExecuteTemplate("PaletteSQLSchema", sqlSchemaTemplate, args)
		if err != nil {
			return nil, err
		}
		args.Query = query
		statement, err := gogen.ExecuteTemplate("PaletteSQLSetup", sqlSetupTemplate, args)
		if err != nil {
			return nil, err
		}
		setup = append(setup, statement)
	}
	return setup, nil
}
