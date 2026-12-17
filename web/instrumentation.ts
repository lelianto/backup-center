export async function register() {
  if (process.env.NEXT_RUNTIME === "nodejs") {
    (await import("./lib/managed-notifications")).startManagedNotifications();
    (await import("./lib/managed-worker")).startManagedSchedules();
  }
}
