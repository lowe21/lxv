package model

import (
	"github.com/gogf/gf/v2/text/gstr"
)

func OnEqual(leftField, rightField string) string {
	return leftField + "=" + rightField
}

func OnNotEqual(leftField, rightField string) string {
	return leftField + "!=" + rightField
}

func OnLT(leftField, rightField string) string {
	return leftField + "<" + rightField
}

func OnLTE(leftField, rightField string) string {
	return leftField + "<=" + rightField
}

func OnGT(leftField, rightField string) string {
	return leftField + ">" + rightField
}

func OnGTE(leftField, rightField string) string {
	return leftField + ">=" + rightField
}

func OnIsNull(field string) string {
	return field + " IS NULL"
}

func OnIsNotNull(field string) string {
	return field + " IS NOT NULL"
}

func OnAnd(conditions ...string) string {
	return combineConditions(" AND ", conditions...)
}

func OnOr(conditions ...string) string {
	return combineConditions(" OR ", conditions...)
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
