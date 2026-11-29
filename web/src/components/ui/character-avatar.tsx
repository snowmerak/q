import { useState } from "react";
import { Bot } from "lucide-react";
import { cn } from "@/lib/utils";

const sizes = {
  xs: { container: "h-5 w-5", icon: "h-3 w-3" },
  sm: { container: "h-7 w-7", icon: "h-3.5 w-3.5" },
  md: { container: "h-8 w-8", icon: "h-4 w-4" },
  lg: { container: "h-16 w-16", icon: "h-8 w-8" },
};

export function CharacterAvatar({
  name,
  avatarArtifactId,
  mediaUrl = (id) => `/api/v1/media/${encodeURIComponent(id)}`,
  size = "md",
  className,
}: {
  name: string;
  avatarArtifactId?: string;
  mediaUrl?: (artifactId: string) => string;
  size?: keyof typeof sizes;
  className?: string;
}) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const src = avatarArtifactId ? mediaUrl(avatarArtifactId) : "";
  const showPhoto = src && failedSrc !== src;

  return (
    <span
      className={cn(
        "block shrink-0 overflow-hidden rounded-full",
        sizes[size].container,
        !showPhoto && "flex items-center justify-center bg-secondary text-secondary-foreground",
        className,
      )}
    >
      {showPhoto ? (
        <img
          src={src}
          alt={name}
          className="h-full w-full object-cover"
          onError={() => setFailedSrc(src)}
        />
      ) : (
        <Bot aria-hidden="true" className={sizes[size].icon} />
      )}
    </span>
  );
}
