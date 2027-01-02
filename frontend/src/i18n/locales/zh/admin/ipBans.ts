export default {
  ipBans: {
    title: 'IP 封禁',
    description: '管理已封禁的客户端 IP / CIDR。封禁后该 IP 将立即无法访问管理后台接口（/api/v1/admin/*）与认证登录接口（/api/v1/auth/*、/api/v1/mcp/*），不影响网站页面浏览与正常业务。',
    scopeNotice: '当前封禁仅拦截管理后台接口（/api/v1/admin/*、/api/v1/plugin-ui/*）、认证登录接口（/api/v1/auth/*）及管理 MCP 接口（/api/v1/mcp/*），实时生效并支持多实例同步，不会阻断网站页面、客户端下载更新与正常模型代理；同一 IP 通过网页端使用非管理员账号登录失败累计 3 次将自动加入本封禁列表；客户端登录、真实管理员账号、当前管理员自身 IP 与本地回环地址均受保护，防止误封。',
    addBan: '添加封禁 IP',
    empty: '暂无已封禁的 IP',
    loadFailed: '加载已封禁 IP 列表失败',
    filters: {
      q: '搜索',
      qPlaceholder: '搜索 IP / CIDR、封禁原因或操作人'
    },
    columns: {
      ipOrCidr: 'IP / CIDR',
      status: '有效期 / 状态',
      reason: '封禁原因',
      source: '来源',
      operator: '操作人',
      createdAt: '封禁时间'
    },
    status: {
      permanent: '永久封禁',
      temporary: '定时封禁',
      expiresAt: '截止 {time}',
      expired: '已过期'
    },
    source: {
      manual: '手动添加',
      auditLog: '操作日志',
      auditLogWithId: '操作日志 #{id}',
      autoLoginGuard: '登录风控自动封禁'
    },
    operator: {
      system: '系统自动'
    },
    duration: {
      permanent: '永久封禁',
      '1h': '1 小时',
      '24h': '24 小时',
      '7d': '7 天',
      '30d': '30 天'
    },
    actions: {
      ban: '封禁 IP',
      unban: '取消封禁',
      viewList: '查看封禁列表'
    },
    createDialog: {
      title: '封禁 IP / CIDR',
      ipLabel: '目标 IP 或 CIDR',
      ipPlaceholder: '例如 1.2.3.4 或 1.2.3.0/24',
      ipHint: '支持单个 IPv4/IPv6 或 CIDR 网段（IPv4 最小 /16，IPv6 最小 /48）；不能封禁当前自身 IP 与回环地址。',
      durationLabel: '封禁时长',
      reasonLabel: '封禁原因（可选）',
      reasonPlaceholder: '例如：高频恶意扫描、异常请求等',
      confirm: '确认封禁',
      submitting: '封禁中...',
      success: '已封禁 {ip}',
      failed: '封禁 IP 失败'
    },
    unbanConfirm: {
      title: '取消封禁 IP',
      message: '确定取消对 {ip} 的封禁吗？取消后该 IP 将立即恢复访问服务器。',
      confirm: '确认取消封禁',
      success: '已取消对 {ip} 的封禁',
      failed: '取消封禁失败'
    }
  }
}
