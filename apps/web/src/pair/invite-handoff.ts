const UNREADABLE =
  "Doriterm could not read the clipboard. Paste the invite into the field with Ctrl+V (Cmd+V on a Mac).";
/** Only an expiring invitation crosses the iOS storage partitions; neither private key is exported. */
export async function carryInvite(
  link: string,
  clipboard: Pick<Clipboard, "writeText"> = navigator.clipboard,
): Promise<void> {
  await clipboard.writeText(link);
}

async function readClipboard(clipboard: Pick<Clipboard, "readText">): Promise<string> {
  try {
    return await clipboard.readText();
  } catch {
    throw new Error(UNREADABLE);
  }
}

export async function pasteInvite(
  clipboard: Pick<Clipboard, "readText" | "writeText"> = navigator.clipboard,
): Promise<string> {
  const link = await readClipboard(clipboard);
  await clipboard.writeText("");
  return link;
}
