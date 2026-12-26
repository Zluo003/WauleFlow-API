-- 用户邀请返利支付宝提现申请表（幂等创建，零 DELETE）
CREATE TABLE IF NOT EXISTS user_affiliate_withdraw_requests (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    channel VARCHAR(32) NOT NULL DEFAULT 'alipay',
    amount DECIMAL(20,8) NOT NULL CHECK (amount > 0),
    alipay_account VARCHAR(128) NOT NULL,
    alipay_real_name VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    admin_note TEXT NOT NULL DEFAULT '',
    processed_by BIGINT NULL REFERENCES users(id),
    processed_at TIMESTAMPTZ NULL,
    ledger_id BIGINT NULL REFERENCES user_affiliate_ledger(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_uawr_user_created
    ON user_affiliate_withdraw_requests (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_uawr_status_created
    ON user_affiliate_withdraw_requests (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_uawr_ledger_id
    ON user_affiliate_withdraw_requests (ledger_id)
    WHERE ledger_id IS NOT NULL;

COMMENT ON TABLE user_affiliate_withdraw_requests IS '用户邀请返利提现申请（支付宝线下打款确认与驳回退回）';
COMMENT ON COLUMN user_affiliate_withdraw_requests.channel IS '提现渠道：alipay';
COMMENT ON COLUMN user_affiliate_withdraw_requests.status IS '申请状态：pending|paid|rejected';
COMMENT ON COLUMN user_affiliate_withdraw_requests.ledger_id IS '标记已转账时关联写入的 user_affiliate_ledger(action=withdraw) 流水 ID';
