package model

import (
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/text/gstr"
)

func PolygonRaw(coords [][][]float64) gdb.Raw {
	texts := make([]string, 0, len(coords))
	for _, coord := range coords {
		points := make([]string, 0, len(coord)+1)
		for _, point := range coord {
			if len(point) != 2 {
				continue
			}
			points = append(points, gstr.JoinAny(point, " "))
		}
		if len(points) > 0 && points[0] != points[len(points)-1] {
			points = append(points, points[0])
		}
		texts = append(texts, gstr.Join(points, ", "))
	}

	return gdb.Raw("ST_GeomFromText('POLYGON((" + gstr.Join(texts, "), (") + "))', 0)")
}

func Increment(column string, value float64) *gdb.Counter {
	return &gdb.Counter{
		Field: column,
		Value: value,
	}
}
