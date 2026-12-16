# internal/zipout/

**`internal/zipout/`**: The one zip writer (#3099): a list of entries streamed into a zip on any `io.Writer`, each entry's bytes opened only when it is written. Every entry name passes `CleanName` once, here: forward slashes, no `..`, no absolute path, no drive letter, no NUL, no duplicate. Used by the zip of several resources (`manage_resource download_link`, #3089) and the site release export (#3093). Knows nothing about where entries come from or who may read them; callers decide that before an entry is listed.
