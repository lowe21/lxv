package model

import (
	"github.com/gogf/gf/v2/text/gstr"
)

func Field(table, column string, alias ...string) string {
	field := column
	if table != "" {
		field = table + "." + column
	}
	field = "`" + gstr.ReplaceByArray(field, []string{"`", "``", ".", "`.`"}) + "`"
	if len(alias) > 0 && alias[0] != "" {
		field += " AS `" + gstr.Replace(alias[0], "`", "``") + "`"
	}

	return field
}
