import { execFileSync } from "child_process";

declare const data: string;
export { data };

// The newest release tag, not package.json: a hotfix is tagged on its own branch, so main can be behind.
// "0.0.0" when the clone has no tags.
export default {
  load() {
    const tags = execFileSync("git", ["tag", "--sort=-v:refname"], { encoding: "utf8" }).split("\n");
    return tags.find((tag) => /^v\d+\.\d+\.\d+$/.test(tag))?.slice(1) ?? "0.0.0";
  },
};
