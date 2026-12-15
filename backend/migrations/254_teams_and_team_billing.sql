-- 个人/团队账号体系与主从双账本计费基础设施

CREATE TABLE IF NOT EXISTS teams (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    owner_user_id BIGINT NOT NULL REFERENCES users(id),
    status VARCHAR(20) NOT NULL DEFAULT 'active',
    max_members INT NOT NULL DEFAULT 20,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT teams_status_check CHECK (status IN ('active', 'suspended', 'dissolved')),
    CONSTRAINT teams_max_members_check CHECK (max_members >= 1)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_teams_active_owner
    ON teams (owner_user_id)
    WHERE status <> 'dissolved';

CREATE INDEX IF NOT EXISTS idx_teams_status
    ON teams (status);

CREATE TABLE IF NOT EXISTS team_applications (
    id BIGSERIAL PRIMARY KEY,
    applicant_user_id BIGINT NOT NULL REFERENCES users(id),
    team_name VARCHAR(128) NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    auto_approved BOOLEAN NOT NULL DEFAULT FALSE,
    reviewed_by BIGINT NULL REFERENCES users(id),
    reviewed_at TIMESTAMPTZ NULL,
    reject_reason VARCHAR(500) NOT NULL DEFAULT '',
    created_team_id BIGINT NULL REFERENCES teams(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT team_applications_status_check CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_team_apps_pending_applicant
    ON team_applications (applicant_user_id)
    WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS idx_team_applications_status_created
    ON team_applications (status, created_at DESC);

CREATE TABLE IF NOT EXISTS team_members (
    id BIGSERIAL PRIMARY KEY,
    team_id BIGINT NOT NULL REFERENCES teams(id),
    user_id BIGINT NOT NULL REFERENCES users(id),
    role VARCHAR(16) NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    leave_reason VARCHAR(16) NULL,
    allocated_balance NUMERIC(20,8) NOT NULL DEFAULT 0,
    frozen_balance NUMERIC(20,8) NOT NULL DEFAULT 0,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    leaving_at TIMESTAMPTZ NULL,
    left_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT team_members_role_check CHECK (role IN ('owner', 'member')),
    CONSTRAINT team_members_status_check CHECK (status IN ('active', 'leaving', 'left', 'removed')),
    CONSTRAINT team_members_leave_reason_check CHECK (leave_reason IS NULL OR leave_reason IN ('left', 'removed')),
    CONSTRAINT team_members_frozen_balance_non_negative CHECK (frozen_balance >= 0)
);

-- 单用户同一时刻最多归属 1 个活跃团队（owner 与 member 共用，根除跨团竞态）
CREATE UNIQUE INDEX IF NOT EXISTS uq_team_members_active_user
    ON team_members (user_id)
    WHERE status = 'active';

-- 同一用户在同一团队内不得同时存在多条未收口记录（active / leaving）
CREATE UNIQUE INDEX IF NOT EXISTS uq_team_members_non_terminal_pair
    ON team_members (team_id, user_id)
    WHERE status IN ('active', 'leaving');

CREATE INDEX IF NOT EXISTS idx_team_members_team_status
    ON team_members (team_id, status);

CREATE INDEX IF NOT EXISTS idx_team_members_user_status
    ON team_members (user_id, status);

CREATE TABLE IF NOT EXISTS team_invitations (
    id BIGSERIAL PRIMARY KEY,
    team_id BIGINT NOT NULL REFERENCES teams(id),
    inviter_user_id BIGINT NOT NULL REFERENCES users(id),
    invitee_email VARCHAR(255) NOT NULL,
    invitee_user_id BIGINT NOT NULL REFERENCES users(id),
    initial_quota NUMERIC(20,8) NOT NULL DEFAULT 0,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    expires_at TIMESTAMPTZ NOT NULL,
    responded_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT team_invitations_status_check CHECK (status IN ('pending', 'accepted', 'rejected', 'cancelled', 'expired')),
    CONSTRAINT team_invitations_initial_quota_non_negative CHECK (initial_quota >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_team_invitations_pending
    ON team_invitations (team_id, invitee_user_id)
    WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS idx_team_invitations_invitee_status
    ON team_invitations (invitee_user_id, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_team_invitations_team_status
    ON team_invitations (team_id, status, created_at DESC);

CREATE TABLE IF NOT EXISTS team_quota_ledger (
    id BIGSERIAL PRIMARY KEY,
    team_id BIGINT NOT NULL REFERENCES teams(id),
    team_member_id BIGINT NOT NULL REFERENCES team_members(id),
    owner_user_id BIGINT NOT NULL REFERENCES users(id),
    member_user_id BIGINT NOT NULL REFERENCES users(id),
    operator_user_id BIGINT NULL REFERENCES users(id),
    action VARCHAR(32) NOT NULL,
    amount NUMERIC(20,8) NOT NULL,
    owner_balance_before NUMERIC(20,8) NOT NULL,
    owner_balance_after NUMERIC(20,8) NOT NULL,
    member_allocated_before NUMERIC(20,8) NOT NULL,
    member_allocated_after NUMERIC(20,8) NOT NULL,
    ref_hold_id VARCHAR(64) NULL,
    idempotency_key VARCHAR(128) NULL,
    note VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT team_quota_ledger_action_check CHECK (
        action IN (
            'allocate',
            'reclaim',
            'leave_refund',
            'remove_refund',
            'leaving_hold_refund',
            'leaving_overdraft_absorb',
            'post_leave_usage_settle'
        )
    ),
    CONSTRAINT team_quota_ledger_amount_non_negative CHECK (amount >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_team_quota_ledger_idem
    ON team_quota_ledger (team_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_team_quota_ledger_team_created
    ON team_quota_ledger (team_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_team_quota_ledger_member_created
    ON team_quota_ledger (team_member_id, created_at DESC);

-- usage_logs 增加团队归属列用于隐私隔离与按成员消费统计
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS team_id BIGINT NULL,
    ADD COLUMN IF NOT EXISTS team_member_id BIGINT NULL;

CREATE INDEX IF NOT EXISTS idx_usage_logs_team_created
    ON usage_logs (team_id, created_at DESC)
    WHERE team_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_usage_logs_team_user_created
    ON usage_logs (team_id, user_id, created_at DESC)
    WHERE team_id IS NOT NULL;

-- 预置团队与门户收口默认系统配置（仅缺失时写入，不覆盖已有环境配置）
INSERT INTO settings (key, value, updated_at) VALUES
    ('team_application_auto_approve', 'false', NOW()),
    ('team_max_members_default', '20', NOW()),
    ('disable_user_self_service_api_keys', 'false', NOW()),
    ('web_user_portal_disabled', 'false', NOW())
ON CONFLICT (key) DO NOTHING;
