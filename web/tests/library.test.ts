import { expect, test } from "bun:test";
import { fileURL, libraryItems, sameFiles, visibleFiles } from "../src/library";
import { availableIndices, isCancellable, isPausable, isRetryable } from "../src/queue";

const files = [
  { ID: "a", Name: "Music/First_song [123456789abc].mp3", Size: 12, Date: 1 },
  { ID: "b", Name: "Videos/B.mp4", Title: "Another", Size: 8, Date: 2 },
];

test("progress updates reuse only identical Library snapshots", () => {
  expect(sameFiles(files, structuredClone(files))).toBe(true);
  for (const change of [
    { ID: "c" }, { Name: "C" }, { Title: "Changed" },
    { Size: 15 }, { Cover: "cover" }, { Date: 3 },
  ]) {
    expect(sameFiles(files, [{ ...files[0], ...change }, files[1]])).toBe(false);
  }
  expect(sameFiles(files, files.slice(1))).toBe(false);
  expect(sameFiles(files, files.toReversed())).toBe(false);
});

test("Library titles, search, sorting and downloads preserve file identity", () => {
  const rows = libraryItems(files);
  expect(rows[0].Title).toBe("First song");
  expect(visibleFiles(rows, "Audio", "music", "Name")).toEqual([rows[0]]);
  expect(visibleFiles(rows, "All files", "another", "Name")).toEqual([rows[1]]);
  expect(visibleFiles(rows, "All files", "", "Name")[0].ID).toBe("b");
  expect(visibleFiles(rows, "All files", "", "Largest")[0].ID).toBe("a");
  expect(visibleFiles(rows, "All files", "", "Newest")[0].ID).toBe("b");
  expect(rows[0].ID).toBe("a");
  expect(fileURL("a", true)).toBe("files/a?save");
});

test("queue controls and imports skip ineligible items", () => {
  expect(isCancellable({ Status: "cancelling" })).toBe(false);
  expect(isPausable({ Status: "downloading" })).toBe(true);
  expect(isRetryable({ Status: "failed" })).toBe(true);
  const Items = [false, true, false].map((Unavailable) => ({ Unavailable }));
  expect(availableIndices({ Items })).toEqual([0, 2]);
});
