package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/ent/schema/mixins"
)

// TeamApplication 个人账号申请成为团队主账号的审批单 schema。
type TeamApplication struct {
	ent.Schema
}

func (TeamApplication) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "team_applications"},
	}
}

func (TeamApplication) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (TeamApplication) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("applicant_user_id"),
		field.String("team_name").
			MaxLen(128).
			NotEmpty(),
		field.Text("reason").
			Default(""),
		field.String("status").
			MaxLen(20).
			Default("pending"),
		field.Bool("auto_approved").
			Default(false),
		field.Int64("reviewed_by").
			Optional().
			Nillable(),
		field.Time("reviewed_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.String("reject_reason").
			MaxLen(500).
			Default(""),
		field.Int64("created_team_id").
			Optional().
			Nillable(),
	}
}

func (TeamApplication) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("applicant_user_id"),
		index.Fields("status", "created_at"),
	}
}
