package model

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gcode"
	"github.com/gogf/gf/v2/os/gcache"
	"github.com/gogf/gf/v2/text/gstr"

	"github.com/lowe21/lxv/pkg/errcode"
)

type DAO[T any] interface {
	DB() gdb.DB
	Table() string
	Ctx(ctx context.Context) *gdb.Model
	Entity() *T
}

func Transaction[T any](ctx context.Context, dao DAO[T], fn func(context.Context, gdb.TX) error, opts ...Option) (err error) {
	if fn != nil {
		if ctx == nil {
			ctx = dao.Ctx(ctx).GetCtx()
		}

		inTransaction := gdb.TXFromCtx(ctx, dao.DB().GetGroup()) != nil
		invalidator := cacheInvalidatorFromCtx(ctx)
		if inTransaction && invalidator == nil {
			return errcode.New(gcode.CodeDbOperationError, "transaction context missing cache invalidator")
		}

		options := parseOptions(opts...)

		for retry := range options.txRetries + 1 {
			if err = ctx.Err(); err != nil {
				return
			}

			retryInvalidator := invalidator
			if !inTransaction {
				retryInvalidator = &cacheInvalidator{}
			}

			if err = dao.Ctx(ctx).Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
				return fn(context.WithValue(ctx, invalidatorCtxKey, retryInvalidator), tx)
			}); err == nil {
				if !inTransaction {
					retryInvalidator.Flush(ctx, dao.DB())
					if invalidator != nil {
						invalidator.Merge(retryInvalidator)
					}
				}
				return
			}

			if inTransaction || retry == options.txRetries {
				return
			}
			if mysqlError, ok := errors.AsType[*mysql.MySQLError](err); !ok || mysqlError.Number != 1213 {
				return
			}

			select {
			case <-time.After(10 * time.Millisecond << min(retry, 3)):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}

	return
}

func Exist[T any](ctx context.Context, dao DAO[T], opts ...Option) (exist bool, err error) {
	options := parseOptions(opts...)

	model := dao.Ctx(ctx)
	model = applyScopes(model, options)
	model = applyWhere(model, options)

	return model.Exist()
}

func Count[T any](ctx context.Context, dao DAO[T], opts ...Option) (count int, err error) {
	options := parseOptions(opts...)

	model := dao.Ctx(ctx)
	model = applyScopes(model, options)
	model = applyWhere(model, options)

	return model.Count()
}

func Sum[T any](ctx context.Context, dao DAO[T], opts ...Option) (sum float64, err error) {
	options := parseOptions(opts...)

	model := dao.Ctx(ctx)
	model = applyScopes(model, options)
	model = applyWhere(model, options)

	return model.Sum(options.column)
}

func Avg[T any](ctx context.Context, dao DAO[T], opts ...Option) (avg float64, err error) {
	options := parseOptions(opts...)

	model := dao.Ctx(ctx)
	model = applyScopes(model, options)
	model = applyWhere(model, options)

	return model.Avg(options.column)
}

func FindModel[T any](ctx context.Context, dao DAO[T], opts ...Option) (model *gdb.Model, err error) {
	options := parseOptions(opts...)

	return findModel(ctx, dao, options)
}

func FindList[T any](ctx context.Context, dao DAO[T], opts ...Option) (entities []*T, totalCount int, err error) {
	options := parseOptions(opts...)

	model, err := findModel(ctx, dao, options)
	if err != nil {
		return
	}

	return findList[T](model, options)
}

func FindListJoin[T any](ctx context.Context, model *gdb.Model, opts ...Option) (entities []*T, totalCount int, err error) {
	options := parseOptions(opts...)

	model = model.Clone().Ctx(ctx)
	model = applyScopes(model, options)
	if len(options.fields) > 0 {
		model = model.Fields(options.fields...)
	}
	model = applyWhere(model, options)

	return findList[T](model, options)
}

func FindListUnionAll[T any](ctx context.Context, dao DAO[T], models []*gdb.Model, opts ...Option) (entities []*T, totalCount int, err error) {
	options := parseOptions(opts...)

	if len(models) == 0 {
		err = errcode.New(gcode.CodeDbOperationError, "union models are empty")
		return
	}

	model := dao.DB().Model("(?) AS `t`", dao.Ctx(ctx).UnionAll(models...)).Ctx(ctx).Unscoped()
	model = applyScopes(model, options)
	model = applyWhere(model, options)

	return findList[T](model, options)
}

func FindAll[T any](ctx context.Context, dao DAO[T], opts ...Option) (entities []*T, err error) {
	options := parseOptions(opts...)

	model, err := findModel(ctx, dao, options)
	if err != nil {
		return
	}
	if options.order != "" {
		model = model.Order(options.order)
	}
	if options.limit > 0 {
		model = model.Limit(options.limit)
	}
	if options.forUpdate {
		model = model.LockUpdate()
	}

	err = model.Scan(&entities)

	return
}

func FindOne[T any](ctx context.Context, dao DAO[T], opts ...Option) (entity *T, err error) {
	options := parseOptions(opts...)
	if len(options.uk) == 0 {
		err = errcode.New(gcode.CodeDbOperationError, "unique key is empty")
		return
	}
	options.fields = nil

	model, err := findModel(ctx, dao, options)
	if err != nil {
		return
	}
	model = model.Where(options.uk)
	if len(options.partition) > 0 {
		model = model.Where(options.partition)
	}
	if options.forUpdate {
		model = model.LockUpdate()
	} else if len(options.scopes) == 0 && len(options.conditions) == 0 && len(options.conditionOrs) == 0 {
		model = model.Cache(
			cacheOption(dao.DB(), dao.Table(), options.cacheKey, time.Hour),
		)
	}

	err = model.Scan(&entity)

	return
}

func Insert[T any](ctx context.Context, dao DAO[T], do any, opts ...Option) (affected int64, err error) {
	options := parseOptions(opts...)

	model := dao.Ctx(ctx)
	if len(options.cacheKeys) > 0 {
		model = model.Hook(
			cacheHandler(dao.DB(), dao.Table(), options.cacheKeys...),
		)
	}

	var result sql.Result
	if len(options.duplicate) > 0 {
		result, err = model.OnDuplicate(options.duplicate).Save(do)
	} else {
		result, err = model.Insert(do)
	}
	if err != nil {
		return
	}

	return result.RowsAffected()
}

func InsertOrFail[T any](ctx context.Context, dao DAO[T], do any, opts ...Option) (err error) {
	affected, err := Insert(ctx, dao, do, opts...)
	if err != nil {
		return
	}
	if affected == 0 {
		err = errcode.ErrOperationFailed
	}

	return
}

func UpdateOne[T any](ctx context.Context, dao DAO[T], do any, opts ...Option) (affected int64, err error) {
	options := parseOptions(opts...)
	if len(options.uk) == 0 {
		err = errcode.New(gcode.CodeDbOperationError, "unique key is empty")
		return
	}

	model := dao.Ctx(ctx).Where(options.uk)
	model = applyWhere(model, options)
	if len(options.cacheKeys) > 0 {
		model = model.Hook(
			cacheHandler(dao.DB(), dao.Table(), options.cacheKeys...),
		)
	}

	return model.Limit(1).UpdateAndGetAffected(do)
}

func UpdateOneOrFail[T any](ctx context.Context, dao DAO[T], do any, opts ...Option) (err error) {
	affected, err := UpdateOne(ctx, dao, do, opts...)
	if err != nil {
		return
	}
	if affected == 0 {
		err = errcode.ErrOperationFailed
	}

	return
}

func DeleteOne[T any](ctx context.Context, dao DAO[T], opts ...Option) (affected int64, err error) {
	options := parseOptions(opts...)
	if len(options.uk) == 0 {
		err = errcode.New(gcode.CodeDbOperationError, "unique key is empty")
		return
	}

	model := dao.Ctx(ctx).Where(options.uk)
	model = applyWhere(model, options)
	if len(options.cacheKeys) > 0 {
		model = model.Hook(
			cacheHandler(dao.DB(), dao.Table(), options.cacheKeys...),
		)
	}

	result, err := model.Limit(1).Delete()
	if err != nil {
		return
	}

	return result.RowsAffected()
}

func DeleteOneOrFail[T any](ctx context.Context, dao DAO[T], opts ...Option) (err error) {
	affected, err := DeleteOne(ctx, dao, opts...)
	if err != nil {
		return
	}
	if affected == 0 {
		err = errcode.ErrOperationFailed
	}

	return
}

func Cache[T any](_ context.Context, dao DAO[T]) (cache *gcache.Cache) {
	return dao.DB().GetCache()
}

func DeleteCache[T any](ctx context.Context, dao DAO[T], opts ...Option) (err error) {
	options := parseOptions(opts...)

	if len(options.cacheKeys) > 0 {
		cacheInvalidate(ctx, dao.DB(), dao.Table(), options.cacheKeys...)
	}

	return
}

func applyScopes(model *gdb.Model, options *Options) *gdb.Model {
	if len(options.scopes) > 0 {
		model = model.Handler(options.scopes...)
	}

	return model
}

func applyWhere(model *gdb.Model, options *Options) *gdb.Model {
	if options.omitNilCondition {
		model = model.OmitNilWhere()
	}
	for _, condition := range options.conditions {
		model = model.Where(condition)
	}
	for _, conditionOr := range options.conditionOrs {
		builder := model.Builder()
		for column, value := range conditionOr {
			builder = builder.WhereOr(column, value)
		}
		model = model.Where(builder)
	}

	return model
}

func findModel[T any](ctx context.Context, dao DAO[T], options *Options) (model *gdb.Model, err error) {
	model = dao.Ctx(ctx)
	model = applyScopes(model, options)

	if len(options.fields) > 0 {
		model = applyWhere(model.Fields(options.fields...), options)
		return
	}

	if !gstr.Equal(dao.DB().GetConfig().Type, "mysql") {
		model = applyWhere(model, options)
		return
	}

	tableFields, err := model.TableFields(dao.Table())
	if err != nil {
		return
	}

	columns := make([]*gdb.TableField, 0, len(tableFields))
	for _, tableField := range tableFields {
		columns = append(columns, tableField)
	}
	sort.Slice(columns, func(i, j int) bool {
		return columns[i].Index < columns[j].Index
	})

	fields := make([]any, 0, len(columns))
	for _, column := range columns {
		field := model.QuoteWord(column.Name)
		switch gstr.ToUpper(column.Type) {
		case "POLYGON", "MULTIPOLYGON":
			fields = append(fields, gdb.Raw("ST_AsGeoJSON("+field+") AS "+field))
		default:
			fields = append(fields, field)
		}
	}

	return applyWhere(model.Fields(fields...), options), nil
}

func findList[T any](model *gdb.Model, options *Options) (entities []*T, totalCount int, err error) {
	if options.order != "" {
		model = model.Order(options.order)
	}

	page, limit := options.page, options.limit
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}

	result, totalCount, err := model.Page(page, limit).AllAndCount(true)
	if err != nil {
		return
	}

	err = result.Structs(&entities)

	return
}
