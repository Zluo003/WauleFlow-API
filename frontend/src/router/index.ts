/**
 * Vue Router configuration for WauleFlow-API frontend
 * Public showcase & download pages, client bridge routes, and admin-only console.
 */

import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useAdminComplianceStore } from '@/stores/adminCompliance'
import { useNavigationLoadingState } from '@/composables/useNavigationLoading'
import { useRoutePrefetch } from '@/composables/useRoutePrefetch'
import { getSetupStatus } from '@/api/setup'
import { resolveCompletedSetupRedirectPath } from './setupRedirect'
import { resolveRouteDocumentTitle } from './title'

const routes: RouteRecordRaw[] = [
  // ==================== Setup ====================
  {
    path: '/setup',
    name: 'Setup',
    component: () => import('@/views/setup/SetupWizardView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Setup'
    }
  },

  // ==================== Public WauleFlow Site ====================
  {
    path: '/',
    name: 'WauleFlowHome',
    component: () => import('@/views/site/siteHomeView.vue'),
    meta: {
      requiresAuth: false,
      title: 'WauleFlow'
    }
  },
  {
    path: '/home',
    redirect: '/'
  },
  {
    path: '/download',
    name: 'WauleFlowDownload',
    component: () => import('@/views/site/siteDownloadView.vue'),
    meta: {
      requiresAuth: false,
      title: '下载 WauleFlow'
    }
  },

  // ==================== Client & Payment Bridge Routes ====================
  {
    path: '/app/captcha',
    name: 'AppCaptchaBridge',
    component: () => import('@/views/auth/AppCaptchaBridgeView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Captcha Verification',
      titleKey: 'auth.appCaptcha.title'
    }
  },
  {
    path: '/legal/:documentId',
    name: 'LegalDocument',
    component: () => import('@/views/public/LegalDocumentView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Legal Document'
    }
  },
  {
    path: '/payment/result',
    name: 'PaymentResult',
    component: () => import('@/views/user/PaymentResultView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Payment Result',
      titleKey: 'payment.result.success',
      requiresPayment: false
    }
  },
  {
    path: '/payment/stripe',
    name: 'StripePayment',
    component: () => import('@/views/user/StripePaymentView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Stripe Payment',
      titleKey: 'payment.stripePay',
      requiresPayment: false
    }
  },
  {
    path: '/payment/airwallex',
    name: 'AirwallexPayment',
    component: () => import('@/views/user/AirwallexPaymentView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Airwallex Payment',
      titleKey: 'payment.airwallexPay',
      requiresPayment: false
    }
  },
  {
    path: '/payment/stripe-popup',
    name: 'StripePopup',
    component: () => import('@/views/user/StripePopupView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Payment',
      requiresPayment: false
    }
  },

  // ==================== Admin Login & Routes ====================
  {
    path: '/login',
    redirect: '/admin/login'
  },
  {
    path: '/admin/login',
    name: 'AdminLogin',
    component: () => import('@/views/admin/AdminLoginView.vue'),
    meta: {
      requiresAuth: false,
      title: '管理员登录'
    }
  },
  {
    path: '/admin',
    redirect: '/admin/dashboard'
  },
  {
    path: '/admin/dashboard',
    name: 'AdminDashboard',
    component: () => import('@/views/admin/DashboardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Admin Dashboard',
      titleKey: 'admin.dashboard.title',
      descriptionKey: 'admin.dashboard.description'
    }
  },
  {
    path: '/admin/profile',
    name: 'AdminProfile',
    component: () => import('@/views/user/ProfileView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Profile',
      titleKey: 'profile.title',
      descriptionKey: 'profile.description'
    }
  },
  {
    path: '/admin/ops',
    name: 'AdminOps',
    component: () => import('@/views/admin/ops/OpsDashboard.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Ops Monitoring',
      titleKey: 'admin.ops.title',
      descriptionKey: 'admin.ops.description'
    }
  },
  {
    path: '/admin/audit-logs',
    name: 'AdminAuditLogs',
    component: () => import('@/views/admin/AuditLogView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Audit Logs',
      titleKey: 'admin.audit.title',
      descriptionKey: 'admin.audit.description'
    }
  },
  {
    path: '/admin/users',
    name: 'AdminUsers',
    component: () => import('@/views/admin/UsersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'User Management',
      titleKey: 'admin.users.title',
      descriptionKey: 'admin.users.description'
    }
  },
  {
    path: '/admin/teams',
    name: 'AdminTeams',
    component: () => import('@/views/admin/TeamsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Team Management',
      titleKey: 'admin.teams.title',
      descriptionKey: 'admin.teams.description'
    }
  },
  {
    path: '/admin/storage/oss',
    name: 'AdminOSSStorage',
    component: () => import('@/views/admin/OSSStorageView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'OSS Accelerated Storage',
      titleKey: 'admin.storage.oss.title',
      descriptionKey: 'admin.storage.oss.description'
    }
  },
  {
    path: '/admin/groups',
    name: 'AdminGroups',
    component: () => import('@/views/admin/GroupsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Group Management',
      titleKey: 'admin.groups.title',
      descriptionKey: 'admin.groups.description'
    }
  },
  {
    path: '/admin/keys',
    name: 'AdminApiKeys',
    component: () => import('@/views/user/KeysView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'API Keys',
      titleKey: 'keys.title',
      descriptionKey: 'keys.description'
    }
  },
  {
    path: '/keys',
    redirect: '/admin/keys',
    meta: {
      requiresAuth: true,
      requiresAdmin: true
    }
  },
  {
    path: '/admin/channels',
    redirect: '/admin/channels/pricing'
  },
  {
    path: '/admin/channels/pricing',
    name: 'AdminChannels',
    component: () => import('@/views/admin/ChannelsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Channel Management',
      titleKey: 'admin.channels.title',
      descriptionKey: 'admin.channels.description'
    }
  },
  {
    path: '/admin/channels/monitor',
    name: 'AdminChannelMonitor',
    component: () => import('@/views/admin/ChannelMonitorView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Channel Monitor',
      titleKey: 'admin.channelMonitor.title',
      descriptionKey: 'admin.channelMonitor.description'
    }
  },
  {
    path: '/admin/subscriptions',
    name: 'AdminSubscriptions',
    component: () => import('@/views/admin/SubscriptionsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Subscription Management',
      titleKey: 'admin.subscriptions.title',
      descriptionKey: 'admin.subscriptions.description'
    }
  },
  {
    path: '/admin/accounts',
    name: 'AdminAccounts',
    component: () => import('@/views/admin/AccountsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Account Management',
      titleKey: 'admin.accounts.title',
      descriptionKey: 'admin.accounts.description'
    }
  },
  {
    path: '/admin/video-accounts',
    name: 'AdminVideoAccounts',
    component: () => import('@/views/admin/VideoAccountsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      modality: 'video',
      title: 'Video Accounts',
      titleKey: 'admin.videoAccounts.title',
      descriptionKey: 'admin.videoAccounts.description'
    }
  },
  {
    path: '/admin/image-accounts',
    name: 'AdminImageAccounts',
    component: () => import('@/views/admin/VideoAccountsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      modality: 'image',
      title: 'Image Accounts',
      titleKey: 'admin.videoAccounts.imageTitle',
      descriptionKey: 'admin.videoAccounts.imageDescription'
    }
  },
  {
    path: '/admin/audio-accounts',
    name: 'AdminAudioAccounts',
    component: () => import('@/views/admin/VideoAccountsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      modality: 'audio',
      title: 'Audio Accounts',
      titleKey: 'admin.videoAccounts.audioTitle',
      descriptionKey: 'admin.videoAccounts.audioDescription'
    }
  },
  {
    path: '/admin/plugins',
    name: 'AdminPlugins',
    component: () => import('@/views/admin/PluginsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Plugin Management',
      titleKey: 'admin.plugins.title',
      descriptionKey: 'admin.plugins.description'
    }
  },
  {
    path: '/admin/announcements',
    name: 'AdminAnnouncements',
    component: () => import('@/views/admin/AnnouncementsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Announcements',
      titleKey: 'admin.announcements.title',
      descriptionKey: 'admin.announcements.description'
    }
  },
  {
    path: '/admin/proxies',
    name: 'AdminProxies',
    component: () => import('@/views/admin/ProxiesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Proxy Management',
      titleKey: 'admin.proxies.title',
      descriptionKey: 'admin.proxies.description'
    }
  },
  {
    path: '/admin/redeem',
    name: 'AdminRedeem',
    component: () => import('@/views/admin/RedeemView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Redeem Code Management',
      titleKey: 'admin.redeem.title',
      descriptionKey: 'admin.redeem.description'
    }
  },
  {
    path: '/admin/promo-codes',
    name: 'AdminPromoCodes',
    component: () => import('@/views/admin/PromoCodesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Promo Code Management',
      titleKey: 'admin.promo.title',
      descriptionKey: 'admin.promo.description'
    }
  },
  {
    path: '/admin/settings',
    name: 'AdminSettings',
    component: () => import('@/views/admin/SettingsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'System Settings',
      titleKey: 'admin.settings.title',
      descriptionKey: 'admin.settings.description'
    }
  },
  {
    path: '/admin/risk-control',
    name: 'AdminRiskControl',
    component: () => import('@/views/admin/RiskControlView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Risk Control',
      titleKey: 'admin.riskControl.title',
      descriptionKey: 'admin.riskControl.description',
      requiresRiskControl: true
    }
  },
  {
    path: '/admin/prompt-audit',
    name: 'AdminPromptAudit',
    component: () => import('@/features/prompt-audit/PromptAuditView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Prompt Audit',
      titleKey: 'admin.promptAudit.title',
      descriptionKey: 'admin.promptAudit.description',
      requiresRiskControl: true
    }
  },
  {
    path: '/admin/usage',
    name: 'AdminUsage',
    component: () => import('@/views/admin/UsageView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Usage Records',
      titleKey: 'admin.usage.title',
      descriptionKey: 'admin.usage.description'
    }
  },
  {
    path: '/admin/affiliates',
    redirect: '/admin/affiliates/invites'
  },
  {
    path: '/admin/affiliates/invites',
    name: 'AdminAffiliateInvites',
    component: () => import('@/views/admin/affiliates/AdminAffiliateInvitesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Invite Records',
      titleKey: 'nav.affiliateInviteRecords',
      descriptionKey: 'admin.affiliates.invitesDescription'
    }
  },
  {
    path: '/admin/affiliates/rebates',
    name: 'AdminAffiliateRebates',
    component: () => import('@/views/admin/affiliates/AdminAffiliateRebatesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Rebate Records',
      titleKey: 'nav.affiliateRebateRecords',
      descriptionKey: 'admin.affiliates.rebatesDescription'
    }
  },
  {
    path: '/admin/affiliates/transfers',
    name: 'AdminAffiliateTransfers',
    component: () => import('@/views/admin/affiliates/AdminAffiliateTransfersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Transfer Records',
      titleKey: 'nav.affiliateTransferRecords',
      descriptionKey: 'admin.affiliates.transfersDescription'
    }
  },
  {
    path: '/admin/affiliates/withdrawals',
    name: 'AdminAffiliateWithdrawals',
    component: () => import('@/views/admin/affiliates/AdminAffiliateWithdrawalsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Withdraw Requests',
      titleKey: 'nav.affiliateWithdrawRequests',
      descriptionKey: 'admin.affiliates.withdrawalsDescription'
    }
  },
  {
    path: '/admin/orders/dashboard',
    name: 'AdminPaymentDashboard',
    component: () => import('@/views/admin/orders/AdminPaymentDashboardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Payment Dashboard',
      titleKey: 'nav.paymentDashboard',
      requiresPayment: true
    }
  },
  {
    path: '/admin/orders',
    name: 'AdminOrders',
    component: () => import('@/views/admin/orders/AdminOrdersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Order Management',
      titleKey: 'nav.orderManagement',
      requiresPayment: true
    }
  },
  {
    path: '/admin/orders/plans',
    name: 'AdminPaymentPlans',
    component: () => import('@/views/admin/orders/AdminPaymentPlansView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Subscription Plans',
      titleKey: 'nav.paymentPlans',
      requiresPayment: true
    }
  },
  {
    path: '/admin/yingzo-pricing',
    name: 'AdminYingzoPricing',
    component: () => import('@/views/admin/YingzoPricingView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'WauleFlow Pricing',
      titleKey: 'nav.yingzoPricing'
    }
  },
  {
    path: '/admin/client-releases',
    name: 'AdminClientReleases',
    component: () => import('@/views/admin/ClientReleasesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Client Releases',
      titleKey: 'nav.clientReleases'
    }
  },
  {
    path: '/admin/official-skills',
    name: 'AdminOfficialSkills',
    component: () => import('@/views/admin/OfficialSkillsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Official Skills',
      titleKey: 'nav.officialSkills',
      descriptionKey: 'admin.officialSkills.description'
    }
  },
  {
    path: '/admin/ip-bans',
    name: 'AdminIPBans',
    component: () => import('@/views/admin/IPBansView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'IP Bans',
      titleKey: 'nav.ipBans',
      descriptionKey: 'admin.ipBans.description'
    }
  },

  // ==================== 404 Not Found ====================
  {
    path: '/:pathMatch(.*)*',
    name: 'NotFound',
    component: () => import('@/views/NotFoundView.vue'),
    meta: {
      requiresAuth: false,
      title: '页面不存在'
    }
  }
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior(to, _from, savedPosition) {
    if (savedPosition) {
      return savedPosition
    }
    if (to.hash) {
      return { el: to.hash, behavior: 'smooth' }
    }
    return { top: 0 }
  }
})

let authInitialized = false
const navigationLoading = useNavigationLoadingState()
let routePrefetch: ReturnType<typeof useRoutePrefetch> | null = null

const PUBLIC_SITE_PATHS = new Set(['/', '/home', '/download'])

function resolveSafeAdminRedirect(rawRedirect: unknown): string {
  if (typeof rawRedirect === 'string' && rawRedirect.startsWith('/admin') && rawRedirect !== '/admin/login') {
    return rawRedirect
  }
  return '/admin/dashboard'
}

router.beforeEach(async (to, _from, next) => {
  navigationLoading.startNavigation()

  const authStore = useAuthStore()
  if (!authInitialized) {
    authStore.checkAuth()
    authInitialized = true
  }

  // 非管理员会话不允许停留在 Web 端管理登录态中，自动清空。
  if (authStore.isAuthenticated && !authStore.isAdmin) {
    await authStore.logout()
  }

  const appStore = useAppStore()
  const adminSettingsStore = useAdminSettingsStore()
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : [])
  ]
  document.title = resolveRouteDocumentTitle(to, appStore.siteName, customMenuItems)

  // 公开产品官网与下载页始终立即可访问，不受网关后台状态阻塞。
  if (PUBLIC_SITE_PATHS.has(to.path)) {
    next()
    return
  }

  if (to.path === '/setup') {
    try {
      const status = await getSetupStatus()
      if (!status.needs_setup) {
        next(resolveCompletedSetupRedirectPath(authStore.isAuthenticated, authStore.isAdmin))
        return
      }
    } catch {
      // 无法获取 setup 状态时保持页面可达
    }
    next()
    return
  }

  if (to.path === '/admin/login') {
    if (authStore.isAuthenticated && authStore.isAdmin) {
      next(resolveSafeAdminRedirect(to.query.redirect))
      return
    }
    next()
    return
  }

  const requiresAuth = to.meta.requiresAuth === true
  const requiresAdmin = to.meta.requiresAdmin === true

  if (!requiresAuth && !requiresAdmin) {
    next()
    return
  }

  // 管理后台路由：未登录或非管理员一律重定向至管理员专属登录页
  if (!authStore.isAuthenticated) {
    next({
      path: '/admin/login',
      query: to.fullPath && to.fullPath !== '/admin/dashboard' ? { redirect: to.fullPath } : undefined
    })
    return
  }

  if (!authStore.isAdmin) {
    await authStore.logout()
    next({
      path: '/admin/login',
      query: { reason: 'admin_only' }
    })
    return
  }

  // 管理员合规声明检查
  const adminComplianceStore = useAdminComplianceStore()
  if (!adminComplianceStore.initialized) {
    try {
      await adminComplianceStore.fetchStatus()
    } catch (error) {
      const err = error as { status?: number; code?: string; metadata?: Record<string, string> }
      if (err.status === 423 && err.code === 'ADMIN_COMPLIANCE_ACK_REQUIRED') {
        adminComplianceStore.requireAcknowledgement(err.metadata)
      }
    }
  }

  if ((to.meta.requiresPayment || to.meta.requiresRiskControl || to.meta.requiresSubscription) && !appStore.publicSettingsLoaded) {
    try {
      await appStore.fetchPublicSettings()
    } catch (error) {
      console.warn('Failed to load public settings in route guard', error)
    }
  }

  if (
    to.meta.requiresPayment &&
    appStore.publicSettingsLoaded &&
    appStore.cachedPublicSettings?.payment_enabled === false
  ) {
    next('/admin/dashboard')
    return
  }

  if (
    to.meta.requiresRiskControl &&
    appStore.publicSettingsLoaded &&
    appStore.cachedPublicSettings?.risk_control_enabled === false
  ) {
    next('/admin/settings')
    return
  }

  if (
    to.meta.requiresSubscription &&
    appStore.publicSettingsLoaded &&
    appStore.cachedPublicSettings?.subscription_enabled === false
  ) {
    next('/admin/dashboard')
    return
  }

  if (authStore.isSimpleMode) {
    const restrictedPaths = ['/admin/subscriptions', '/admin/redeem']
    if (restrictedPaths.some((path) => to.path.startsWith(path))) {
      next('/admin/dashboard')
      return
    }
  }

  next()
})

router.afterEach((to) => {
  navigationLoading.endNavigation()

  if (!routePrefetch) {
    routePrefetch = useRoutePrefetch(router)
  }
  routePrefetch.triggerPrefetch(to)
})

router.onError((error) => {
  console.error('Router error:', error)

  const isChunkLoadError =
    error.message?.includes('Failed to fetch dynamically imported module') ||
    error.message?.includes('Loading chunk') ||
    error.message?.includes('Loading CSS chunk') ||
    error.name === 'ChunkLoadError'

  if (isChunkLoadError) {
    const reloadKey = 'chunk_reload_attempted'
    const lastReload = sessionStorage.getItem(reloadKey)
    const now = Date.now()

    if (!lastReload || now - parseInt(lastReload, 10) > 10000) {
      sessionStorage.setItem(reloadKey, now.toString())
      window.location.reload()
    } else {
      console.error('Chunk load error persists after reload. Please clear browser cache.')
    }
  }
})

export default router
