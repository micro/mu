# Bundled starters

These self-contained MIT-licensed app packages are generated from
[micro/xyz at 72d495b](https://github.com/micro/xyz/tree/72d495b40cb72248406bfd0e3b41e8d1a4786151).
The source repository remains canonical. Keep the included MIT notice when
refreshing these files. Only bundle apps that need no separate assets or services.

From the chosen XYZ checkout, run the following with `MU_CHECKOUT` set to the path to this repository:

```sh
for slug in shopping-list pattern-play; do
  python3 scripts/publish.py "$slug" --server http://localhost:8080 \
    --output "$MU_CHECKOUT/service/apps/starters/$slug.json"
done
```

Review the resulting packages and update the revision above. Mu never fetches
app code from GitHub during installation. Already installed copies are not updated.
