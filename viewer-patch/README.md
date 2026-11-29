# IMSessions viewer patch

This adds the `IMSessions` LEAP API to the Alchemy viewer. sl-leap-chat-tui's `imapi`
provider uses it for IMs, group chats and conferences. Without it, sl-leap-chat-tui
falls back to reading conversations from the viewer's UI. The API is documented in
[the main README](../README.md#the-imsessions-api).

It is two new files and two lines in `indra/newview/CMakeLists.txt`:

```
indra/newview/alimlistener.h
indra/newview/alimlistener.cpp
indra/newview/CMakeLists.txt     (adds the two files to the source lists)
```

`indra/newview/` here holds copies of the two files, and `imsessions-api.patch`
has the whole change.

## Applying

From the root of an Alchemy checkout:

```sh
git apply /path/to/sl-leap-chat-tui/viewer-patch/imsessions-api.patch
```

Then build the viewer as usual. The patch was made against Alchemy commit
`80a7db3351`. If `git apply` refuses because `CMakeLists.txt` has moved on, copy
the two files from `indra/newview/` and add `alimlistener.cpp` and
`alimlistener.h` to the source and header lists in
`indra/newview/CMakeLists.txt` by hand.

To check a built viewer has the API, look for `using imapi` in its log once
sl-leap-chat-tui's bridge is running.

## License

These files are viewer code and are licensed under the **GNU LGPL 2.1**, like
the rest of the viewer (see the header of each file), not under sl-leap-chat-tui's MIT
license.
