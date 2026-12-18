export async function register() {
  if (process.env.NEXT_RUNTIME === "nodejs") {
    (await import("./lib/managed-notifications")).startManagedNotifications();
    const workers = await import("./lib/managed-worker");
    workers.startManagedSchedules();
    workers.registerGracefulShutdown();
  }
}
