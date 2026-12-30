package model

import (
	"github.com/gogf/gf/v2/text/gstr"
)

func OnEqual(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + "=" + parseField(rightAlias, rightField)
}

func OnNotEqual(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + "!=" + parseField(rightAlias, rightField)
}

func OnLT(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + "<" + parseField(rightAlias, rightField)
}

func OnLTE(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + "<=" + parseField(rightAlias, rightField)
}

func OnGT(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + ">" + parseField(rightAlias, rightField)
}

func OnGTE(leftAlias, leftField, rightAlias, rightField string) string {
	return parseField(leftAlias, leftField) + ">=" + parseField(rightAlias, rightField)
}

func OnIsNull(alias, field string) string {
	return parseField(alias, field) + " IS NULL"
}

func OnIsNotNull(alias, field string) string {
	return parseField(alias, field) + " IS NOT NULL"
}

func OnAnd(conditions ...string) string {
	return combineConditions(" AND ", conditions...)
}

func OnOr(conditions ...string) string {
	return combineConditions(" OR ", conditions...)
}

func parseField(alias, field string) string {
	if alias != "" {
		field = alias + "." + field
	}

	return "`" + gstr.ReplaceByArray(field, []string{"`", "``", ".", "`.`"}) + "`"
}

func combineConditions(separator string, conditions ...string) string {
	items := make([]string, 0, len(conditions))
	for _, condition := range conditions {
		if condition = gstr.Trim(condition); condition != "" {
			items = append(items, "("+condition+")")
		}
	}

	return gstr.Join(items, separator)
}
