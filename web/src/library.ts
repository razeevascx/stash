export type Media = {
  Cover?: string;
  Title?: string;
  ID: string;
  Name: string;
  Size: number;
  Date: number;
};

function fileTitle(name: string) {
  return (
    name
      .split("/")
      .pop()
      ?.replace(/( \[[A-Za-z0-9]{12}\])?\.[^.]+$/, "")
      .replaceAll("_", " ") || name
  );
}

export function mediaType(name: string) {
  if (/\.(jpe?g|png|webp|gif|avif)$/i.test(name)) return "Images";
  if (/\.(srt|vtt|txt|ttml|sbv|scc|dfxp)$/i.test(name)) return "Captions";
  return /\.(mp3|opus|wav|m4a|flac|ogg|oga|aac|weba|aiff|wma)$/i.test(name)
    ? "Audio"
    : "Video";
}

export function titleFor(file: Media) {
  return file.Title || fileTitle(file.Name);
}

// Compact updates reuse the same array. Reconnects and older servers send a full copy.
export function sameFiles(previous: Media[], incoming: Media[]) {
  if (previous === incoming) return true;
  return previous.length === incoming.length && incoming.every((file, i) => {
    const old = previous[i];
    return old.ID === file.ID && old.Name === file.Name &&
      old.Title === file.Title && old.Cover === file.Cover &&
      old.Size === file.Size && old.Date === file.Date;
  });
}

export type LibraryItem = Media & {
  Title: string;
  kind: ReturnType<typeof mediaType>;
};

export function libraryItems(files: Media[]): LibraryItem[] {
  return files.map((file) => ({
    ...file,
    Title: titleFor(file),
    kind: mediaType(file.Name),
  }));
}

export function visibleFiles(
  files: LibraryItem[],
  filter: string,
  term: string,
  order: string,
) {
  return files
    .filter((file) =>
      (filter === "All files" || filter === file.kind) &&
      (!term || file.Name.toLowerCase().includes(term) ||
        file.Title.toLowerCase().includes(term)),
    )
    .sort((a, b) =>
      order === "Name"
        ? a.Title.localeCompare(b.Title)
        : order === "Largest"
          ? b.Size - a.Size
          : order === "Oldest"
            ? a.Date - b.Date
            : b.Date - a.Date,
    );
}

export function fileURL(id: string, save = false) {
  return "files/" + id + (save ? "?save" : "");
}
