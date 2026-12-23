package logparse

import (
	"encoding/json"
	"github.com/amir20/dozzle/internal/container"
	"reflect"
	"testing"
)

func TestParseLog(t *testing.T) {
	tests := []struct {
		name    string
		log     string
		want    container.Fields[string]
		wantErr bool
	}{
		{
			name: "Valid logfmt log",
			log:  `time="2024-06-02T14:30:42Z" level=debug msg="container e23e04da2cb9 started"`,
			want: container.Fields[string]{
				{Key: "time", Value: "2024-06-02T14:30:42Z"},
				{Key: "level", Value: "debug"},
				{Key: "msg", Value: "container e23e04da2cb9 started"},
			},
			wantErr: false,
		},
		{
			name:    "Random test with equal sign",
			log:     "foo bar=baz",
			want:    nil,
			wantErr: true,
		},
		{
			name:    "URL with a query on its own line",
			log:     "    http://127.0.0.1:8888/lab?token=abc123",
			want:    nil,
			wantErr: true,
		},
		{
			name: "URL as a value",
			log:  "level=info url=http://127.0.0.1:8888/lab?token=abc123",
			want: container.Fields[string]{
				{Key: "level", Value: "info"},
				{Key: "url", Value: "http://127.0.0.1:8888/lab?token=abc123"},
			},
			wantErr: false,
		},
		{
			name: "Valid log with key and trailing no value",
			log:  "key1=value1 key2=",
			want: container.Fields[string]{
				{Key: "key1", Value: "value1"},
				{Key: "key2", Value: ""},
			},
			wantErr: false,
		},
		{
			name: "Valid log with key and no values",
			log:  "key1=value1 key2= key3=bar",
			want: container.Fields[string]{
				{Key: "key1", Value: "value1"},
				{Key: "key2", Value: ""},
				{Key: "key3", Value: "bar"},
			},
			wantErr: false,
		},
		{
			name: "Valid log",
			log:  "key1=value1 key2=value2",
			want: container.Fields[string]{
				{Key: "key1", Value: "value1"},
				{Key: "key2", Value: "value2"},
			},
			wantErr: false,
		},
		{
			name: "Extra spaces before keys are skipped",
			log:  " level=info  msg=hello",
			want: container.Fields[string]{
				{Key: "level", Value: "info"},
				{Key: "msg", Value: "hello"},
			},
			wantErr: false,
		},
		{
			name: "Extra spaces around quoted values are skipped",
			log:  `level=info  msg="hello world"  count=3`,
			want: container.Fields[string]{
				{Key: "level", Value: "info"},
				{Key: "msg", Value: "hello world"},
				{Key: "count", Value: "3"},
			},
			wantErr: false,
		},
		{
			name: "Tabs separate fields outside quoted values",
			log:  "\tlevel=warn\tmsg=\"retry\tlater\"\t count=3\t",
			want: container.Fields[string]{
				{Key: "level", Value: "warn"},
				{Key: "msg", Value: "retry\tlater"},
				{Key: "count", Value: "3"},
			},
		},
		{
			name:    "Whitespace-only line is not logfmt",
			log:     "   ",
			want:    nil,
			wantErr: true,
		},
		{
			name: "Escaped quotes and backslashes in quoted values",
			log:  `level=info msg="failed to open \"config.yml\"" path="C:\\temp"`,
			want: container.Fields[string]{
				{Key: "level", Value: "info"},
				{Key: "msg", Value: `failed to open "config.yml"`},
				{Key: "path", Value: `C:\temp`},
			},
			wantErr: false,
		},
		{
			name: "Quoted value with undecodable escape is kept as-is",
			log:  `msg="foo \q bar"`,
			want: container.Fields[string]{
				{Key: "msg", Value: `foo \q bar`},
			},
			wantErr: false,
		},
		{
			name:    "Broken format with unexpected quotes",
			log:     `key1=value"1"= key2="value2"`,
			want:    nil,
			wantErr: true,
		},
		{
			name:    "Quote inside a bare value",
			log:     `title=The"Matrix" year=1999`,
			want:    nil,
			wantErr: true,
		},
		{
			name:    "Quoted part after bare text",
			log:     `a=x"y" b=1`,
			want:    nil,
			wantErr: true,
		},
		{
			name:    "Single quote inside a bare value",
			log:     `a=x"y b=1`,
			want:    nil,
			wantErr: true,
		},
		{
			name: "Key right after a closing quote keeps its first byte",
			log:  `a="x"bc=1`,
			want: container.Fields[string]{
				{Key: "a", Value: "x"},
				{Key: "bc", Value: "1"},
			},
			wantErr: false,
		},
		{
			name: "Quoted value at the end of the line",
			log:  `a=1 b="x y"`,
			want: container.Fields[string]{
				{Key: "a", Value: "1"},
				{Key: "b", Value: "x y"},
			},
			wantErr: false,
		},
		{
			name:    "Invalid log with unclosed quotes",
			log:     "key1=\"value1 key2=value2",
			want:    nil,
			wantErr: true,
		},
		{
			name:    "Plain text log",
			log:     "foo bar baz",
			want:    nil,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLogFmt(tt.log)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseLogFmt() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				jsonGot, _ := json.MarshalIndent(got, "", "  ")
				jsonWant, _ := json.MarshalIndent(tt.want, "", "  ")
				t.Errorf("ParseLogFmt() = %v, want %v", string(jsonGot), string(jsonWant))
			}
		})
	}
}
