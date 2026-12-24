// Package migrations вбудовує SQL-міграції у виконуваний файл.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
