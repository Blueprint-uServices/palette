package storage

var cacheOperationTemplate = `digest := sha256.Sum256(append([]byte({{printf "%q" .KeyPrefix}}), args...))
	key := hex.EncodeToString(digest[:])
	{{- if eq .Operation "read"}}
	var value []byte
	_, err := handler.backend.Get(ctx, key, &value)
	return value, err
	{{- else if eq .Operation "delete"}}
	return nil, handler.backend.Delete(ctx, key)
	{{- else}}
	return nil, handler.backend.Put(ctx, key, args)
	{{- end}}`

var mongoOperationTemplate = `collection, err := handler.backend.GetCollection(ctx, {{printf "%q" .Store}}, {{printf "%q" .Collection}})
	if err != nil {
		return nil, err
	}
	key := hex.EncodeToString(args)
	{{- if ne .Operation "write"}}
	filter := bson.D{
		{Key: {{printf "%q" .KeyTag}}, Value: key},
	}
	{{- end}}
	{{- if or (eq .Operation "read") (eq .Operation "write")}}
	type record struct {
		{{.KeyField}} string {{.KeyStructTag}}
		{{- range .Fields}}
		{{.Name}} []byte {{.StructTag}}
		{{- end}}
	}
	{{- end}}
	{{- if eq .Operation "read"}}
	cursor, err := collection.FindOne(ctx, filter)
	if err != nil {
		return nil, err
	}
	var value record
	_, err = cursor.One(ctx, &value)
	return value.{{.ResultField}}, err
	{{- else if eq .Operation "write"}}
	return nil, collection.InsertOne(ctx, record{
		{{.KeyField}}: key,
		{{- range .Fields}}
		{{.Name}}: args,
		{{- end}}
	})
	{{- else if eq .Operation "update"}}
	update := bson.D{
		{Key: "$set", Value: bson.D{
			{{- range .Fields}}
			{Key: {{printf "%q" .Tag}}, Value: args},
			{{- end}}
		}},
	}
	_, err = collection.UpdateOne(ctx, filter, update)
	return nil, err
	{{- else}}
	return nil, collection.DeleteOne(ctx, filter)
	{{- end}}`

var sqlQueryTemplate = `{{- if eq .Operation "read" -}}
SELECT {{index .Fields 0}} FROM {{.Table}} WHERE {{.Key}} = ?
{{- else if eq .Operation "write" -}}
INSERT INTO {{.Table}} ({{.Key}}{{range .Fields}}, {{.}}{{end}}) VALUES (?{{range .Fields}}, ?{{end}}) ON DUPLICATE KEY UPDATE {{range $i, $field := .Fields}}{{if $i}}, {{end}}{{$field}} = VALUES({{$field}}){{end}}
{{- else if eq .Operation "update" -}}
UPDATE {{.Table}} SET {{range $i, $field := .Fields}}{{if $i}}, {{end}}{{$field}} = ?{{end}} WHERE {{.Key}} = ?
{{- else -}}
DELETE FROM {{.Table}} WHERE {{.Key}} = ?
{{- end -}}`

var sqlSchemaTemplate = `CREATE TABLE IF NOT EXISTS {{.Table}} ({{.Key}} VARCHAR(255) PRIMARY KEY{{range .Fields}}, {{.}} LONGBLOB{{end}})`

var sqlOperationTemplate = `digest := sha256.Sum256(args)
	key := hex.EncodeToString(digest[:])
	{{- if eq .Operation "read"}}
	rows, err := handler.backend.Query(ctx, {{printf "%q" .Query}}, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var value []byte
	err = rows.Scan(&value)
	return value, err
	{{- else if eq .Operation "write"}}
	_, err := handler.backend.Exec(ctx, {{printf "%q" .Query}}, key{{range .Fields}}, args{{end}})
	return nil, err
	{{- else if eq .Operation "update"}}
	_, err := handler.backend.Exec(ctx, {{printf "%q" .Query}}{{range .Fields}}, args{{end}}, key)
	return nil, err
	{{- else}}
	_, err := handler.backend.Exec(ctx, {{printf "%q" .Query}}, key)
	return nil, err
	{{- end}}`

var sqlSetupTemplate = `if _, err := store.Exec(ctx, {{printf "%q" .Query}}); err != nil {
		return nil, err
	}`
