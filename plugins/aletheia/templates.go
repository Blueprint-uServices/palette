package aletheia

var omitCascadeTemplate = `return nil, nil`

var peerTemplate = `{{- if eq .Pattern "Un-1" -}}
	args = append([]byte({{printf "%q" .KeyPrefix}}), args...)
	if _, err := {{.Receiver}}.{{.Peer}}(ctx, args); err != nil {
		return nil, err
	}
	{{- else -}}
	peerValue, peerErr := {{.Receiver}}.{{.Peer}}(ctx, args)
	if peerErr != nil || peerValue == nil {
		return nil, peerErr
	}
	{{- if ne .Pattern "EI-1"}}
	args = peerValue
	{{- end}}
	{{- if .DelayMS}}
	timer := time.NewTimer({{.DelayMS}} * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	{{- end}}
	{{- end}}
	{{.Native}}`

var conflictingWriteTemplate = `collection, err := handler.backend.GetCollection(ctx, {{printf "%q" .Store}}, {{printf "%q" .Collection}})
	if err != nil {
		return nil, err
	}
	type record struct {
		{{.KeyField}} string {{printf "%q" .KeyTag}}
		{{.UniqueField}} string {{printf "%q" .UniqueTag}}
	}
	return nil, collection.InsertOne(ctx, record{
		{{.KeyField}}: hex.EncodeToString(args),
		{{.UniqueField}}: {{printf "%q" .UniqueValue}},
	})`
