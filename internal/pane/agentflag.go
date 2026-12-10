package pane

// agentFlag is runpane's own flag for the agent a tab runs. It is declared apart because the
// repository guard that keeps the agents' flags in internal/agent exempts this one file: the
// flag is Pane's, and its value always comes from agent.ID.
const agentFlag = "--agent"
