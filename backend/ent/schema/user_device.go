package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// UserDevice 跨网协作在线设备记录。
type UserDevice struct {
	ent.Schema
}

func (UserDevice) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "user_devices"},
	}
}

func (UserDevice) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (UserDevice) Fields() []ent.Field {
	return []ent.Field{
		field.String("device_id").MaxLen(128).NotEmpty().Unique(),
		field.Int64("user_id"),
		field.String("device_name").MaxLen(128).Default(""),
		field.String("platform").MaxLen(32).Default(""),
		field.String("public_key").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.JSON("lan_addrs", []string{}).Optional(),
		field.Int("peer_port").Default(43125),
		field.Bool("online").Default(false),
		field.Time("last_seen_at").Default(time.Now),
	}
}

func (UserDevice) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "online"),
	}
}
