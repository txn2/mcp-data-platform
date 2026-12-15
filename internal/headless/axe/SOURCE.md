# Source of the files in this directory

axe-core, the accessibility rule set a capture runs on its page when it asks for `accessibility` (#3076). It is embedded in the platform binary and handed to the renderer over the DevTools protocol, so nothing is fetched when a capture runs.

| File | Package | Version | Integrity (npm tarball) | License |
|---|---|---|---|---|
| axe.min.js, LICENSE, LICENSE-3RD-PARTY.txt | axe-core | 4.14.1 | sha512-FHfa+lmNjQZfJz1q8wKqIDwC6DExcHt/pkjNQb09a3NPjCKg2rhu5qb2S4r76ASyFNNtuFooJpZe37OgudVGtQ== | MPL-2.0 |

axe.min.js is the package's own file, unchanged: sha256 29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c. To upgrade, `npm pack axe-core@<version>`, check the tarball's integrity against `npm view axe-core@<version> dist.integrity`, copy the three files and update this table.
