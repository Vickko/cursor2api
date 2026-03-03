package protocol

import pb "cursor2api/gen/cursorpb"

// DefaultAgentTools is the set of tools enabled by default for agent mode.
var DefaultAgentTools = []pb.ClientSideToolV2{
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_READ_FILE,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_LIST_DIR,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RIPGREP_SEARCH,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_RUN_TERMINAL_COMMAND_V2,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_EDIT_FILE,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_FILE_SEARCH,
	pb.ClientSideToolV2_CLIENT_SIDE_TOOL_V2_GLOB_FILE_SEARCH,
}
