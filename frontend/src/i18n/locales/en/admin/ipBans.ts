export default {
  ipBans: {
    title: 'IP Bans',
    description: 'Manage banned client IPs and CIDRs. Banned IPs are immediately blocked from admin APIs (/api/v1/admin/*) and auth/login APIs (/api/v1/auth/*, /api/v1/mcp/*) without blocking website pages or normal gateway traffic.',
    scopeNotice: 'Bans apply only to admin APIs (/api/v1/admin/*, /api/v1/plugin-ui/*), auth/login APIs (/api/v1/auth/*), and management MCP APIs (/api/v1/mcp/*) with real-time multi-instance sync. Website pages, client downloads/updates, and normal model proxy calls remain accessible. Any IP failing web login with a non-admin account 3 times is automatically banned. Desktop client logins, real admin accounts, your current admin IP, and loopback addresses are protected.',
    addBan: 'Ban IP',
    empty: 'No banned IPs yet',
    loadFailed: 'Failed to load banned IPs',
    filters: {
      q: 'Search',
      qPlaceholder: 'Search IP / CIDR, reason, or operator'
    },
    columns: {
      ipOrCidr: 'IP / CIDR',
      status: 'Status / Expiry',
      reason: 'Reason',
      source: 'Source',
      operator: 'Operator',
      createdAt: 'Banned At'
    },
    status: {
      permanent: 'Permanent',
      temporary: 'Temporary',
      expiresAt: 'Until {time}',
      expired: 'Expired'
    },
    source: {
      manual: 'Manual',
      auditLog: 'Audit Log',
      auditLogWithId: 'Audit Log #{id}',
      autoLoginGuard: 'Auto Login Guard'
    },
    operator: {
      system: 'System'
    },
    duration: {
      permanent: 'Permanent',
      '1h': '1 hour',
      '24h': '24 hours',
      '7d': '7 days',
      '30d': '30 days'
    },
    actions: {
      ban: 'Ban IP',
      unban: 'Unban',
      viewList: 'View Ban List'
    },
    createDialog: {
      title: 'Ban IP / CIDR',
      ipLabel: 'Target IP or CIDR',
      ipPlaceholder: 'e.g. 1.2.3.4 or 1.2.3.0/24',
      ipHint: 'Supports a single IPv4/IPv6 address or CIDR range (IPv4 >= /16, IPv6 >= /48). Your current IP and loopback addresses cannot be banned.',
      durationLabel: 'Duration',
      reasonLabel: 'Reason (Optional)',
      reasonPlaceholder: 'e.g. Suspicious scanning or abusive traffic',
      confirm: 'Confirm Ban',
      submitting: 'Banning...',
      success: 'Banned {ip}',
      failed: 'Failed to ban IP'
    },
    unbanConfirm: {
      title: 'Unban IP',
      message: 'Are you sure you want to unban {ip}? This IP will immediately regain access to the server.',
      confirm: 'Confirm Unban',
      success: 'Unbanned {ip}',
      failed: 'Failed to unban IP'
    }
  }
}
