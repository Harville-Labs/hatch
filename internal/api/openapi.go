package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Harville-Labs/hatch/crew/task"
)

var pathParam = regexp.MustCompile(`\{(\w+)\}`)

type object = map[string]any

var openAPI = sync.OnceValues(func() ([]byte, error) {
	schemas := object{"Error": object{
		"type": "object", "required": []string{"error"},
		"properties": object{"error": object{"type": "string", "description": "what went wrong and what to do about it"}},
	}, "OAuthError": object{
		"type": "object", "required": []string{"error"},
		"properties": object{"error": object{"type": "string"}, "error_description": object{"type": "string"}},
	}}
	paths := object{}
	for _, op := range []struct {
		path, id, summary string
		fields            []string
		answer            reflect.Type
	}{
		{"/connect/device", "startConnecting", "Ask for a code that connects an app (RFC 8628 device authorization)", []string{"client_id", "scope"}, reflect.TypeFor[DeviceCode]()},
		{"/connect/token", "finishConnecting", "Get the app's token once its user approved it (RFC 8628 access token)", []string{"grant_type", "client_id", "device_code"}, reflect.TypeFor[AppToken]()},
	} {
		answer, err := component(op.answer, schemas, true)
		if err != nil {
			return nil, err
		}
		fields := object{}
		for _, f := range op.fields {
			fields[f] = object{"type": "string"}
		}
		paths[op.path] = object{"post": object{
			"operationId": op.id, "summary": op.summary, "security": []object{},
			"requestBody": object{"required": true, "content": object{"application/x-www-form-urlencoded": object{"schema": object{"type": "object", "required": op.fields, "properties": fields}}}},
			"responses": object{
				"200": object{"description": "OK", "content": object{"application/json": object{"schema": answer}}},
				"400": object{"description": "Refused, or not approved yet: error is an OAuth error code such as authorization_pending.", "content": object{"application/json": object{"schema": reference("OAuthError")}}},
			},
		}}
	}
	for _, op := range v1Routes {
		described, err := describe(op, schemas)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", op.method, op.path, err)
		}
		if paths[op.path] == nil {
			paths[op.path] = object{}
		}
		paths[op.path].(object)[strings.ToLower(op.method)] = described
	}
	spec, err := json.MarshalIndent(object{
		"openapi": "3.1.0",
		"info": object{
			"title": "hatch", "version": "1",
			"description": "Create and use hatch workspaces from another app. Within v1, hatch may add routes, optional inputs and answer fields, so ignore fields you don't know. It never removes or renames one.",
		},
		"servers":    []object{{"url": v1Prefix}},
		"security":   []object{{"token": []string{}}},
		"paths":      paths,
		"components": object{"schemas": schemas, "securitySchemes": object{"token": object{"type": "http", "scheme": "bearer", "description": "A connected app's token, or one the user made on the web app's Account page."}}},
	}, "", "  ")
	return append(spec, '\n'), err
})

func describe(op v1Route, schemas object) (object, error) {
	out, err := component(op.out, schemas, true)
	if err != nil {
		return nil, err
	}
	params := []object{}
	for _, m := range pathParam.FindAllStringSubmatch(op.path, -1) {
		params = append(params, object{"name": m[1], "in": "path", "required": true, "schema": object{"type": "string"}})
	}
	for _, q := range op.query {
		params = append(params, object{"name": q.name, "in": "query", "required": q.required, "description": q.description, "schema": object{"type": "string"}})
	}
	needs := "Needs no scope."
	if op.scope != "" {
		needs = fmt.Sprintf("Needs the `%s` scope.", op.scope)
	}
	described := object{
		"operationId": op.id, "summary": op.summary,
		"description": needs,
		"parameters":  params,
		"responses": object{
			strconv.Itoa(op.status): object{"description": http.StatusText(op.status), "content": object{"application/json": object{"schema": out}}},
			"default":               object{"description": "The request was refused or failed.", "content": object{"application/json": object{"schema": reference("Error")}}},
		},
	}
	if op.in == reflect.TypeFor[noBody]() {
		return described, nil
	}
	in, err := component(op.in, schemas, false)
	if err != nil {
		return nil, err
	}
	for _, p := range params {
		if p["in"] == "path" {
			dropProperty(schemas[schemaName(op.in)].(*jsonschema.Schema), p["name"].(string))
		}
	}
	described["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": in}}}
	return described, nil
}

func schemaName(t reflect.Type) string {
	switch t {
	case reflect.TypeFor[task.View]():
		return "Task"
	case reflect.TypeFor[task.List]():
		return "TaskList"
	case reflect.TypeFor[V1Task]():
		return "TaskInput"
	}
	return strings.TrimPrefix(t.Name(), "V1")
}

func reference(name string) object {
	return object{"$ref": "#/components/schemas/" + name}
}

func component(t reflect.Type, schemas object, answer bool) (object, error) {
	if schemas[schemaName(t)] == nil {
		schema, err := jsonschema.ForType(t, &jsonschema.ForOptions{})
		if err != nil {
			return nil, err
		}
		if answer {
			open(schema)
		}
		schemas[schemaName(t)] = schema
	}
	return reference(schemaName(t)), nil
}

func open(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Properties) > 0 {
		s.AdditionalProperties = nil
	}
	open(s.Items)
	open(s.AdditionalProperties)
	for _, p := range s.Properties {
		open(p)
	}
}

func dropProperty(s *jsonschema.Schema, name string) {
	delete(s.Properties, name)
	s.Required = without(s.Required, name)
	s.PropertyOrder = without(s.PropertyOrder, name)
}

func without(names []string, name string) []string {
	var kept []string
	for _, n := range names {
		if n != name {
			kept = append(kept, n)
		}
	}
	return kept
}
