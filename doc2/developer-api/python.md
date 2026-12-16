# Python client

The dependency-free client is under `sdk/python/phgo`.

```python
from phgo import PhgoClient

client = PhgoClient(r"C:\Tools\phytozome-go\core.bin")
catalog = client.list_species("phytozome", "soybean")
print(catalog["species"])
```

```python
import json
from pathlib import Path
from phgo import PhgoClient

request = json.loads(Path("request.json").read_text(encoding="utf-8"))
result = PhgoClient(r"C:\Tools\phytozome-go\core.bin").run_workflow(request)
Path("result.json").write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
```

Convenience methods mirror the public registry: `describe`, `list_species`,
`search_keywords`, `run_keyword`, `resolve_sequence`, `runtime_status`,
`install_runtime`, `inspect_session`, and `run_workflow`.

The convenience methods mirror the public registry: `describe`,
`list_species`, `search_keywords`, `run_keyword`, `resolve_sequence`,
`runtime_status`, `install_runtime`, `inspect_session`, and `run_workflow`.

```python
client.run_keyword({
    "source": {"database": "phytozome", "species": "Arabidopsis thaliana"},
    "terms": [{"term": "AT1G01010", "symbol_name": "NAC001"}],
    "export": {"directory": r"C:\results\NAC", "fasta_header_mode": "phgo_lite"},
})
```

`scripts/phgo_batch.py` is a ready-to-run wrapper. Controllers needing live
progress should start `api serve` and consume `event` notifications.

