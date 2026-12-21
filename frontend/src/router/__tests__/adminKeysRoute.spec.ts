import { beforeEach, describe, expect, it, vi } from 'vitest'

const authState = vi.hoisted(() => ({
  isAuthenticated: false,
  isAdmin: false,
  isSimpleMode: false,
  checkAuth: vi.fn(),
  logout: vi.fn(async () => {
    authState.isAuthenticated = false
    authState.isAdmin = false
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authState
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    siteName: 'WauleFlow',
    publicSettingsLoaded: true,
    cachedPublicSettings: { custom_menu_items: [] },
    fetchPublicSettings: vi.fn()
  })
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({
    customMenuItems: []
  })
}))

vi.mock('@/stores/adminCompliance', () => ({
  useAdminComplianceStore: () => ({
    initialized: true,
    fetchStatus: vi.fn(),
    requireAcknowledgement: vi.fn()
  })
}))

vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({
    startNavigation: vi.fn(),
    endNavigation: vi.fn()
  })
}))

vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({
    triggerPrefetch: vi.fn()
  })
}))

vi.mock('@/api/setup', () => ({
  getSetupStatus: vi.fn().mockResolvedValue({ needs_setup: false })
}))

import router from '@/router'

describe('admin-only API keys routes (/admin/keys and /keys)', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    authState.isAuthenticated = false
    authState.isAdmin = false
    authState.isSimpleMode = false
    await router.push('/')
    await router.isReady()
  })

  it('redirects unauthenticated visitors from /admin/keys and /keys to /admin/login', async () => {
    await router.push('/admin/keys')
    expect(router.currentRoute.value.path).toBe('/admin/login')
    expect(router.currentRoute.value.query.redirect).toBe('/admin/keys')

    await router.push('/keys')
    expect(router.currentRoute.value.path).toBe('/admin/login')
    expect(router.currentRoute.value.query.redirect).toBe('/admin/keys')
  })

  it('logs out non-admin users and blocks access to /admin/keys and /keys', async () => {
    authState.isAuthenticated = true
    authState.isAdmin = false

    await router.push('/admin/keys')
    expect(authState.logout).toHaveBeenCalledTimes(1)
    expect(router.currentRoute.value.path).toBe('/admin/login')

    authState.isAuthenticated = true
    authState.isAdmin = false
    await router.push('/keys')
    expect(authState.logout).toHaveBeenCalledTimes(2)
    expect(router.currentRoute.value.path).toBe('/admin/login')
  })

  it('allows authenticated admins to access /admin/keys and redirects /keys to /admin/keys', async () => {
    authState.isAuthenticated = true
    authState.isAdmin = true

    await router.push('/admin/keys')
    expect(router.currentRoute.value.path).toBe('/admin/keys')
    expect(router.currentRoute.value.name).toBe('AdminApiKeys')

    await router.push('/')
    await router.push('/keys')
    expect(router.currentRoute.value.path).toBe('/admin/keys')
    expect(router.currentRoute.value.name).toBe('AdminApiKeys')
  })
})
