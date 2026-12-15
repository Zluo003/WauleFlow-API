export function resolveCompletedSetupRedirectPath(isAuthenticated: boolean, isAdmin: boolean): string {
  if (isAuthenticated && isAdmin) {
    return '/admin/dashboard'
  }

  return '/admin/login'
}
