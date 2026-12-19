# The README demo: one advisory and one query with their owners, on the bundled
# examples/. Record it with https://github.com/charmbracelet/vhs in an image that
# adds a linux fleet-bom to ghcr.io/charmbracelet/vhs, with examples/ mounted at
# /examples:
#   docker run --rm -v "$PWD":/vhs -v "$PWD/../examples":/examples:ro <image> demo.tape
Output demo.gif
Set Shell "bash"
Set FontSize 14
Set Width 1600
Set Height 620
Set Theme "GitHub Dark"
Set TypingSpeed 35ms
Set Padding 20
Hide
Type `export PS1='$ ' && mkdir -p /tmp/demo && cp -r /examples /tmp/demo/examples && cd /tmp/demo && clear` Enter
Sleep 1s
Show
Type "fleet-bom scan --only EKS-EOL-VERSIONS examples/fleet/*" Sleep 300ms Enter
Sleep 5s
Type "clear" Enter
Type `fleet-bom query "node@>=26.0.0 <26.15.1" examples/fleet/*` Sleep 400ms Enter
Sleep 8s
