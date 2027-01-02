import { useEffect, useRef } from "react";
import { FileAudio, FileImage, FileVideo, X } from "lucide-react";
import type { Attachment } from "./api";
import "./media.css";

export const mediaAccept = ".jpg,.jpeg,.png,.gif,.webp,.mp4,.webm,.mov,.wav,.mp3,.flac,.ogg";

function size(n: number) {
  return n < 1048576 ? Math.ceil(n / 1024) + " KiB" : (n / 1048576).toFixed(1) + " MiB";
}

function Icon({ mime }: { mime: string }) {
  if (mime.startsWith("image/")) return <FileImage />;
  if (mime.startsWith("video/")) return <FileVideo />;
  return <FileAudio />;
}

function Thumbnail({ file }: { file: File }) {
  const image = useRef<HTMLImageElement>(null);
  useEffect(() => {
    if (!image.current) return;
    const url = URL.createObjectURL(file);
    image.current.src = url;
    return () => URL.revokeObjectURL(url);
  }, [file]);
  return <img ref={image} alt="" />;
}

export function Uploads({ files, disabled, remove }: {
  files: File[];
  disabled: boolean;
  remove: (index: number) => void;
}) {
  return (
    <div className="media-list" aria-label="보낼 첨부파일">
      {files.map((file, i) => (
        <div className="media-item" key={i} title={file.name}>
          {/^image\/(jpeg|png|gif|webp)$/.test(file.type)
            ? <Thumbnail file={file} /> : <Icon mime={file.type} />}
          <div><strong>{file.name}</strong><small>{size(file.size)}</small></div>
          <button disabled={disabled} onClick={() => remove(i)} aria-label={file.name + " 첨부 취소"}>
            <X />
          </button>
        </div>
      ))}
    </div>
  );
}

export function Attachments({ items }: { items: Attachment[] }) {
  return (
    <div className="media-list" aria-label="보낸 첨부파일">
      {items.map((item, i) => (
        <div className="media-item" key={i} title={item.Name}>
          <Icon mime={item.MIME} />
          <div><strong>{item.Name}</strong><small>{item.MIME} · {size(item.Size)}</small></div>
        </div>
      ))}
    </div>
  );
}
