// llsdcheck runs the viewer's own LLSD code so sl-leap-chat-tui's Go implementation
// can be checked against it. See build.sh and internal/llsd/viewer_test.go.
//
//   llsdcheck emit    print a framed sample event exactly as the viewer's
//                     LLLeap writes it to a plugin's stdin (binary LLSD)
//   llsdcheck parse   read notation LLSD on stdin and parse it exactly as
//                     LLLeap parses plugin output; print it back as binary
#include "linden_common.h"
#include "llsd.h"
#include "llsdserialize.h"
#include "lldate.h"
#include "lluri.h"
#include "lluuid.h"
#include "llsdutil.h"

#include <iostream>
#include <iterator>
#include <sstream>
#include <string>

static LLSD sample()
{
    LLSD data;
    data["message"] = "it's a \"test\" \\ with üñíçødé and a\nnewline";
    data["from"] = "Bob Linden";
    data["from_id"] = LLUUID("01234567-89ab-cdef-0123-456789abcdef");
    data["time"] = 12345.5;
    data["source"] = 1;
    data["chat_type"] = -7;
    data["flag"] = true;
    data["off"] = false;
    data["nothing"] = LLSD();
    data["when"] = LLDate(1700000000.25);
    data["uri"] = LLSD(LLURI("secondlife:///app/agent/x/about"));
    std::vector<U8> bin{0, 1, 2, 255};
    data["bin"] = bin;
    data["list"].append(1);
    data["list"].append("two");
    data["list"].append(LLSD::emptyMap());
    data["empty"] = LLSD::emptyArray();
    return LLSDMap("pump", "reply-pump")("data", data);
}

int main(int argc, char** argv)
{
    std::string mode = argc > 1 ? argv[1] : "";
    if (mode == "emit")
    {
        // Same as LLLeapImpl::wstdin().
        std::ostringstream buffer;
        LLSDSerialize::serialize(sample(), buffer, LLSDSerialize::LLSD_BINARY,
                                 LLSDFormatter::OPTIONS_NONE);
        std::string s = buffer.str();
        std::cout << s.length() << ':' << s;
        return 0;
    }
    if (mode == "parse")
    {
        std::string in((std::istreambuf_iterator<char>(std::cin)), std::istreambuf_iterator<char>());
        std::istringstream is(in);
        LLSD data;
        // Same as LLLeapImpl::rstdout().
        LLPointer<LLSDParser> parser(new LLSDNotationParser());
        S32 status = parser->parse(is, data, in.length());
        if (status == LLSDParser::PARSE_FAILURE)
        {
            std::cerr << "PARSE_FAILURE" << std::endl;
            return 1;
        }
        std::ostringstream out;
        LLSDSerialize::serialize(data, out, LLSDSerialize::LLSD_BINARY, LLSDFormatter::OPTIONS_NONE);
        std::cout << out.str();
        return 0;
    }
    std::cerr << "usage: llsdcheck emit|parse" << std::endl;
    return 2;
}
