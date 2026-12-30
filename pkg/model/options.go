package model

import (
	"github.com/gogf/gf/v2/crypto/gsha256"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/util/gconv"
)

type Sort string

const (
	Asc  Sort = "ASC"
	Desc Sort = "DESC"
)

type Options struct {
	fields           []any
	uk               gdb.Map
	cacheKey         string
	cacheKeys        []string
	conditions       []gdb.Map
	conditionOrs     []gdb.Map
	omitNilCondition bool
	scopes           []gdb.ModelHandler
	partition        gdb.Map
	duplicate        gdb.Map
	column           string
	order            string
	page             int
	limit            int
	forUpdate        bool
	txRetries        int
}

type Option func(*Options)

func WithFields(fields ...any) Option {
	return func(options *Options) {
		if len(fields) > 0 {
			options.fields = fields
		}
	}
}

func WithUK(uk gdb.Map) Option {
	return func(options *Options) {
		for column, value := range uk {
			if column != "" {
				options.uk[column] = value
			}
		}
	}
}

func WithInvalidateUK(invalidateUK gdb.Map) Option {
	return func(options *Options) {
		if len(invalidateUK) > 0 {
			options.cacheKeys = append(options.cacheKeys, gsha256.Encrypt(gconv.String(invalidateUK)))
		}
	}
}

func WithCondition(condition gdb.Map) Option {
	return func(options *Options) {
		if len(condition) > 0 {
			options.conditions = append(options.conditions, condition)
		}
	}
}

func WithConditionOr(conditionOr gdb.Map) Option {
	return func(options *Options) {
		if len(conditionOr) > 0 {
			options.conditionOrs = append(options.conditionOrs, conditionOr)
		}
	}
}

func WithOmitNilCondition() Option {
	return func(options *Options) {
		options.omitNilCondition = true
	}
}

func WithScope(scope gdb.ModelHandler) Option {
	return func(options *Options) {
		if scope != nil {
			options.scopes = append(options.scopes, scope)
		}
	}
}

func WithFrom[T any](dao DAO[T], subModel *gdb.Model, alias string) Option {
	return WithScope(func(model *gdb.Model) *gdb.Model {
		ctx := model.GetCtx()
		db := dao.DB()
		model = db.Model("? AS "+model.QuoteWord(alias), subModel).Ctx(ctx)
		if tx := gdb.TXFromCtx(ctx, db.GetGroup()); tx != nil {
			model = model.TX(tx)
		}

		return model.Safe()
	})
}

func WithAs(alias string) Option {
	return WithScope(func(model *gdb.Model) *gdb.Model {
		return model.As(alias)
	})
}

func WithInnerJoin(args ...string) Option {
	return WithScope(func(model *gdb.Model) *gdb.Model {
		return model.InnerJoin(args...)
	})
}

func WithLeftJoin(args ...string) Option {
	return WithScope(func(model *gdb.Model) *gdb.Model {
		return model.LeftJoin(args...)
	})
}

func WithPartition(partition gdb.Map) Option {
	return func(options *Options) {
		if len(partition) > 0 {
			options.partition = partition
		}
	}
}

func WithDuplicate(duplicate gdb.Map) Option {
	return func(options *Options) {
		if len(duplicate) > 0 {
			options.duplicate = duplicate
		}
	}
}

func WithColumn(column string) Option {
	return func(options *Options) {
		if column != "" {
			options.column = column
		}
	}
}

func WithOrder(column string, sort Sort) Option {
	return func(options *Options) {
		if column != "" {
			order := column
			if sort == Asc || sort == Desc {
				order += " " + string(sort)
			}
			if options.order != "" {
				options.order += ", "
			}
			options.order += order
		}
	}
}

func WithPage(page int) Option {
	return func(options *Options) {
		if page > 0 {
			options.page = page
		}
	}
}

func WithLimit(limit int) Option {
	return func(options *Options) {
		if limit > 0 {
			options.limit = limit
		}
	}
}

func WithForUpdate() Option {
	return func(options *Options) {
		options.forUpdate = true
	}
}

func WithTXRetries(txRetries int) Option {
	return func(options *Options) {
		if txRetries > 0 {
			options.txRetries = txRetries
		}
	}
}

func parseOptions(opts ...Option) *Options {
	options := &Options{
		uk: make(gdb.Map),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(options)
		}
	}
	if len(options.uk) > 0 {
		options.cacheKey = gsha256.Encrypt(gconv.String(options.uk))
		options.cacheKeys = append(options.cacheKeys, options.cacheKey)
	}

	return options
}
