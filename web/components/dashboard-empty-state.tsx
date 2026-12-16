import Image from "next/image";
import type {ReactNode} from "react";
import imageLight from "../public/backup-empty.webp";
import imageDark from "../public/backup-empty-dark.webp";

export function DashboardEmptyState({title, description, children}: {title: string; description: string; children?: ReactNode}) {
  return <div className="dashboard-empty">
    <div className="dashboard-empty-art" aria-hidden="true">
      <Image src={imageLight} alt="" sizes="(max-width: 580px) 144px, 184px" className="empty-image-light"/>
      <Image src={imageDark} alt="" sizes="(max-width: 580px) 144px, 184px" className="empty-image-dark"/>
    </div>
    <div className="dashboard-empty-content">
      <h2>{title}</h2>
      <p>{description}</p>
      {children && <div>{children}</div>}
    </div>
  </div>;
}
