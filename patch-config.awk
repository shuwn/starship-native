# Replace only the four known custom context commands and their shell settings.
BEGIN {
    q=sprintf("%c",39)
    modes["directory"]=1; modes["node"]=1; modes["python"]=1; modes["repo"]=1
}
{
    if ($0 ~ /^\[/) {
        mode=""
        if ($0 ~ /^\[custom\.context_(directory|node|python|repo)\][[:space:]]*$/) {
            mode=$0
            sub(/^\[custom\.context_/,"",mode); sub(/\].*$/,"",mode)
            seen[mode]++
        }
    }
    if (mode!="" && $0 ~ /^[[:space:]]*command[[:space:]]*=/) {
        # Accept original Python, previous Zsh wrapper, or this exact native command.
        if (!(index($0,"prompt_context.py " mode q) ||
              index($0,"vl_prompt_context " mode q) ||
              index($0,"prompt_context\" " mode q))) { bad=1 }
        commands[mode]++
        print "command = " q "\"$HOME/.config/starship/prompt_context\" " mode q
    } else if (mode!="" && $0 ~ /^[[:space:]]*shell[[:space:]]*=/) {
        if (!(index($0,"\"/bin/sh\"") || index($0,"\"/bin/zsh\""))) { bad=1 }
        shells[mode]++
        print "shell = [\"/bin/sh\"]"
    } else {
        print
    }
}
END {
    for (m in modes) {
        if (seen[m]!=1 || commands[m]!=1 || shells[m]!=1) { bad=1 }
    }
    if (bad) exit 2
}
