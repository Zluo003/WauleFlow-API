package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// MediaTaskEvent 多模态任务状态变迁事件。
type MediaTaskEvent struct {
	ent.Schema
}

func (MediaTaskEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "media_task_events"},
	}
}

func (MediaTaskEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("task_id").MaxLen(64).NotEmpty(),
		field.String("event_type").MaxLen(32).NotEmpty(),
		field.String("from_status").MaxLen(24).Default(""),
		field.String("to_status").MaxLen(24).Default(""),
		field.String("message").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.JSON("payload_json", map[string]any{}).Optional(),
		field.Time("created_at").Default(time.Now).Immutable(),
	}
}

func (MediaTaskEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("task_id", "created_at"),
	}
}
