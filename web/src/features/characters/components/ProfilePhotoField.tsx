import { useRef, type ChangeEvent } from "react";
import { CharacterAvatar } from "@/components/app/CharacterAvatar";
import { GlassButton } from "@/components/liquid-glass";

export function ProfilePhotoField({
  labelName,
  avatarArtifactId,
  savedAvatarArtifactId,
  mediaUrl,
  fallbackIcon,
  uploading,
  disabled,
  saveHint,
  onUploadFile,
  onRemove,
}: {
  labelName: string;
  avatarArtifactId: string;
  savedAvatarArtifactId: string;
  mediaUrl: (artifactId: string) => string;
  fallbackIcon: "bot" | "user";
  uploading: boolean;
  disabled: boolean;
  saveHint: string;
  onUploadFile: (e: ChangeEvent<HTMLInputElement>) => void;
  onRemove: () => void;
}) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  return (
    <div className="space-y-1.5">
      <div className="text-sm font-medium">Profile Photo</div>
      <div className="flex items-center gap-3">
        <CharacterAvatar
          name={labelName}
          avatarArtifactId={avatarArtifactId}
          mediaUrl={mediaUrl}
          fallbackIcon={fallbackIcon}
          size="lg"
        />
        <div className="space-y-1.5">
          <input
            ref={inputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            hidden
            onChange={onUploadFile}
          />
          <div className="flex flex-wrap items-center gap-2">
            <GlassButton
              type="button"
              size="sm"
              disabled={disabled}
              onClick={() => inputRef.current?.click()}
            >
              {uploading
                ? "Uploading…"
                : avatarArtifactId
                  ? "Change Photo"
                  : "Upload Photo"}
            </GlassButton>
            {avatarArtifactId && (
              <GlassButton
                type="button"
                size="sm"
                disabled={disabled}
                onClick={onRemove}
                className="text-muted-foreground"
              >
                Remove
              </GlassButton>
            )}
          </div>
          {avatarArtifactId !== savedAvatarArtifactId && (
            <p className="text-xs text-muted-foreground">{saveHint}</p>
          )}
        </div>
      </div>
    </div>
  );
}
