package model

import (
	"github.com/gogf/gf/v2/text/gregex"
	"github.com/gogf/gf/v2/text/gstr"
)

func WhereEqual(column string) string {
	return quoteColumn(column) + "=?"
}

func WhereNotEqual(column string) string {
	return quoteColumn(column) + "!=?"
}

func WhereLT(column string) string {
	return quoteColumn(column) + "<?"
}

func WhereLTE(column string) string {
	return quoteColumn(column) + "<=?"
}

func WhereGT(column string) string {
	return quoteColumn(column) + ">?"
}

func WhereGTE(column string) string {
	return quoteColumn(column) + ">=?"
}

func WhereBetween(column string) string {
	return quoteColumn(column) + " BETWEEN ? AND ?"
}

func WhereNotBetween(column string) string {
	return quoteColumn(column) + " NOT BETWEEN ? AND ?"
}

func WhereIn(column string) string {
	return quoteColumn(column) + " IN (?)"
}

func WhereNotIn(column string) string {
	return quoteColumn(column) + " NOT IN (?)"
}

func WhereLike(column string) string {
	return quoteColumn(column) + " LIKE ?"
}

func WhereNotLike(column string) string {
	return quoteColumn(column) + " NOT LIKE ?"
}

func WhereIsNull(column string) string {
	return quoteColumn(column) + " IS NULL"
}

func WhereIsNotNull(column string) string {
	return quoteColumn(column) + " IS NOT NULL"
}

func WherePointInPolygon(column string) string {
	column = quoteColumn(column)
	point := "ST_GeomFromText(?, 0)"

	return "MBRIntersects(" + column + ", " + point + ") AND ST_Intersects(" + column + ", " + point + ")"
}

func quoteColumn(column string) string {
	if !gregex.IsMatchString("^`(?:[^`]|``)+`(?:\\.`(?:[^`]|``)+`)*$", column) {
		column = "`" + gstr.ReplaceByArray(column, []string{"`", "``", ".", "`.`"}) + "`"
	}

	return column
}
