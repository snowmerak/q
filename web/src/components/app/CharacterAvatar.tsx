import { useState } from "react";
import { Bot, User } from "lucide-react";
import { cn } from "@/lib/utils";

const SIZES = {
  xs: { container: "h-5 w-5", icon: "h-3 w-3" },
  sm: { container: "h-7 w-7", icon: "h-3.5 w-3.5" },
  md: { container: "h-8 w-8", icon: "h-4 w-4" },
  lg: { container: "h-16 w-16", icon: "h-8 w-8" },
} as const;

export function CharacterAvatar({
  name,
  avatarArtifactId,
  mediaUrl = (id) => `/api/v1/media/${encodeURIComponent(id)}`,
  fallbackIcon = "bot",
  size = "md",
  className,
}: {
  name: string;
  avatarArtifactId?: string;
  mediaUrl?: (artifactId: string) => string;
  fallbackIcon?: "bot" | "user";
  size?: keyof typeof SIZES;
  className?: string;
}) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const src = avatarArtifactId ? mediaUrl(avatarArtifactId) : "";
  const showPhoto = Boolean(src) && failedSrc !== src;
  const FallbackIcon = fallbackIcon === "user" ? User : Bot;

  return (
    <span
      className={cn(
        "block shrink-0 overflow-hidden rounded-full ring-1 ring-border/70",
        SIZES[size].container,
        !showPhoto &&
          (fallbackIcon === "user"
            ? "flex items-center justify-center bg-primary/15 text-primary"
            : "flex items-center justify-center bg-secondary text-secondary-foreground"),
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
        <FallbackIcon aria-hidden="true" className={SIZES[size].icon} />
      )}
    </span>
  );
}
