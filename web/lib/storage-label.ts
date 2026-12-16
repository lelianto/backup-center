export function storageProviderName(backend: string | null) {
  switch (backend) {
    case "local": return "Local storage";
    case "drive": return "Google Drive";
    case "s3": return "S3-compatible storage";
    case null: return "rclone remote";
    default: return `rclone (${backend})`;
  }
}
