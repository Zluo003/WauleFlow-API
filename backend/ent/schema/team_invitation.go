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

// TeamInvitation 团队按邮箱发出的成员邀请记录 schema。
type TeamInvitation struct {
	ent.Schema
}

func (TeamInvitation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "team_invitations"},
	}
}

func (TeamInvitation) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.TimeMixin{},
	}
}

func (TeamInvitation) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("team_id"),
		field.Int64("inviter_user_id"),
		field.String("invitee_email").
			MaxLen(255).
			NotEmpty(),
		field.Int64("invitee_user_id"),
		field.Float("initial_quota").
			SchemaType(map[string]string{dialect.Postgres: "numeric(20,8)"}).
			Default(0),
		field.String("status").
			MaxLen(20).
			Default("pending"),
		field.Time("expires_at").
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("responded_at").
			Optional().
			Nillable().
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}

func (TeamInvitation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("invitee_user_id", "status", "created_at"),
		index.Fields("team_id", "status", "created_at"),
	}
}
