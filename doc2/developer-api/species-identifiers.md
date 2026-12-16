# Species identifiers

Species catalogs are provider/release data and can change independently of the
application. Do not hard-code a guessed universal ID table.

```python
from phgo import PhgoClient

client = PhgoClient(r"C:\Tools\phytozome-go\core.bin")
catalog = client.list_species("phytozome", "soybean")
```

Retain `ProteomeID`, `JBrowseName`, `GenomeLabel`, `ReleaseDate`, `IsOfficial`,
and the catalog-resolution date. Text selectors are convenient for exploration;
ambiguous partial matches fail. Numeric IDs are preferred in frozen manifests,
but scripts should log the returned label to detect provider catalog changes.

IDs belong to their database. A Phytozome ID has no implied meaning in Lemna or
TAIR. The release also controls downloadable FASTA and local BLAST cache identity.

