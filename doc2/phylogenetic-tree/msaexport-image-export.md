# MSA image export integration

PHgo's MSA image-export UI, rendering rules, layout syntax, and browser tests
are owned by the [tree-viewer component](https://github.com/KiriKirby/phytozome-go-tree-viewer/tree/main/docs/msaexpor).
The main application's [MSA integration index](./msaexpor/README.md) records
how that component consumes Jalview state and fits the Canvas session boundary.

Do not add a second image-export renderer or use page screenshots. The main
application stages the versioned component Release before embedding it; update
the [component registry](../components/README.md) when the component tag or
asset checksum changes.
