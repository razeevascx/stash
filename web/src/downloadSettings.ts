export const defaults = {
  Folder: "",
  Prefix: "",
  Start: "",
  End: "",
  Sponsor: false,
  Split: false,
  Paused: false,
  Limit: "",
  Minutes: "60",
  Filter: "",
  SkipMembers: true,
  Preset: "",
  Downloader: "",
  Cookies: false,
};
export type Subscription = {
  ID: string;
  Title: string;
  Status: string;
  Next: number;
  Filter: string;
  Folder: string;
  Minutes: number;
  Disabled: boolean;
  SkipMembers: boolean;
};
