/**
* @file alimlistener.cpp
* @brief LEAP API for the IM, group and conference sessions open in the viewer
*
* $LicenseInfo:firstyear=2026&license=viewerlgpl$
* Alchemy Viewer Source Code
* Copyright (C) 2026, Alchemy Viewer Project.
*
* This library is free software; you can redistribute it and/or
* modify it under the terms of the GNU Lesser General Public
* License as published by the Free Software Foundation;
* version 2.1 of the License only.
*
* This library is distributed in the hope that it will be useful,
* but WITHOUT ANY WARRANTY; without even the implied warranty of
* MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
* Lesser General Public License for more details.
*
* You should have received a copy of the GNU Lesser General Public
* License along with this library; if not, write to the Free Software
* Foundation, Inc., 51 Franklin Street, Fifth Floor, Boston, MA  02110-1301  USA
*
* $/LicenseInfo$
*/

#include "llviewerprecompiledheaders.h"

#include "alimlistener.h"

#include "llagent.h"
#include "llagentdata.h"
#include "llavataractions.h"
#include "llavatarnamecache.h"
#include "llcallingcard.h"
#include "llchatservicehistory.h"
#include "llevents.h"
#include "lldbstrings.h"
#include "lllogchat.h"
#include "llsdutil.h"
#include "llstring.h"
#include "stringize.h"
#include "workqueue.h"

#include <memory>

namespace
{
    // Registers "IMSessions" so the viewer builds the listener on first use,
    // when LLIMMgr and LLIMModel exist, rather than at static initialization.
    class ALIMListenerRegistrar final : public LL::LazyEventAPI<ALIMListener>
    {
        using super = LL::LazyEventAPI<ALIMListener>;

    public:
        ALIMListenerRegistrar()
        :   super("IMSessions",
                  "List, follow and send to the IM, group and conference sessions open in the viewer.\n"
                  "Session and message events are posted on the \"IMSessionEvents\" pump.")
        {
            add("getSessions",
                "Reply with [\"sessions\"]: an array of {session_id, name, type, other_participant_id}\n"
                "for every open session. [\"type\"] is \"im\", \"group\" or \"conference\".",
                &listener::getSessions,
                llsd::map("reply", LLSD()));
            add("getHistory",
                "Reply with [\"messages\"]: the last [\"count\"] (default 100) messages of session\n"
                "[\"session_id\"], oldest first, each {from, from_id, message, time}.",
                &listener::getHistory,
                llsd::map("session_id", LLSD(), "reply", LLSD()));
            add("getTranscript",
                "Read the complete transcript of session [\"session_id\"] from the chat log files.\n"
                "Reply with [\"messages\"], oldest first, each {from, from_id, message, time, datetime};\n"
                "[\"total\"], the number of messages in the transcript; and [\"more\"], true if\n"
                "older messages remain. Pages run backwards from the newest message: [\"count\"]\n"
                "(default 1000) messages after skipping the newest [\"skip\"] (default 0).\n"
                "The files are read off the main thread, so the reply comes later.",
                &listener::getTranscript,
                llsd::map("session_id", LLSD(), "reply", LLSD()));
            add("sendMessage",
                "Send [\"message\"] to session [\"session_id\"].",
                &listener::sendMessage,
                llsd::map("session_id", LLSD(), "message", LLSD()));
            add("getFriends",
                "Reply with [\"friends\"]: an array of {id, name, online} for everyone on the\n"
                "friends list. [\"name\"] is empty if the viewer hasn't fetched it yet.",
                &listener::getFriends,
                llsd::map("reply", LLSD()));
            add("getAgent",
                "Reply with the logged-in account: [\"id\"], [\"username\"] (the account name,\n"
                "e.g. \"Alice Resident\") and [\"display_name\"]. Before login, [\"id\"] is the\n"
                "null UUID and the names are empty.",
                &listener::getAgent,
                llsd::map("reply", LLSD()));
            add("startIM",
                "Open a one-to-one conversation with [\"avatar_id\"], as the viewer's \"IM\"\n"
                "buttons do. Reply with its [\"session_id\"]; it is also reported on\n"
                "\"IMSessionEvents\" like any new session.",
                &listener::startIM,
                llsd::map("avatar_id", LLSD(), "reply", LLSD()));
        }
    };

    static ALIMListenerRegistrar sRegistrar;

    // A session as reported to plugins; undefined for kinds we don't report.
    LLSD session_info(const LLIMModel::LLIMSession* session)
    {
        if (!session)
        {
            return LLSD();
        }

        const char* type = nullptr;
        switch (session->mSessionType)
        {
        case LLIMModel::LLIMSession::P2P_SESSION:   type = "im";         break;
        case LLIMModel::LLIMSession::GROUP_SESSION: type = "group";      break;
        case LLIMModel::LLIMSession::ADHOC_SESSION: type = "conference"; break;
        default:                                    return LLSD();
        }

        return llsd::map("session_id", session->mSessionID,
                         "name", session->mName,
                         "type", type,
                         "other_participant_id", session->mOtherParticipantID);
    }

    LLSD session_info(const LLUUID& session_id)
    {
        return session_info(LLIMModel::getInstance()->findIMSession(session_id));
    }
} // anonymous namespace

ALIMListener::ALIMListener(const LL::LazyEventAPIParams& params)
:   LLEventAPI(params)
{
    LLIMMgr::getInstance()->addSessionObserver(this);
    mNewMsgConnection = LLIMModel::getInstance()->addNewMsgCallback(
        [this](const LLSD& msg) { onNewMessage(msg); });
}

ALIMListener::~ALIMListener()
{
    // At shutdown LLIMMgr may already be gone.
    if (LLIMMgr::instanceExists())
    {
        LLIMMgr::getInstance()->removeSessionObserver(this);
    }
}

void ALIMListener::getSessions(const LLSD& request) const
{
    Response response(LLSD(), request);
    LLSD sessions(LLSD::emptyArray());
    for (const auto& [session_id, session] : LLIMModel::getInstance()->mId2SessionMap)
    {
        LLSD info = session_info(session);
        if (info.isDefined())
        {
            sessions.append(info);
        }
    }
    response["sessions"] = sessions;
}

void ALIMListener::getHistory(const LLSD& request) const
{
    Response response(LLSD(), request);
    const LLIMModel::LLIMSession* session = LLIMModel::getInstance()->findIMSession(request["session_id"].asUUID());
    if (!session)
    {
        return response.error(stringize("no open session ", request["session_id"].asString()));
    }

    S32 count = request.has("count") ? request["count"].asInteger() : 100;
    // mMsgs holds the newest message first; reply oldest first.
    LLSD messages(LLSD::emptyArray());
    for (auto it = session->mMsgs.begin(); it != session->mMsgs.end() && count-- > 0; ++it)
    {
        messages.append(llsd::map("from", (*it)["from"],
                                  "from_id", (*it)["from_id"],
                                  "message", (*it)["message"],
                                  "time", (*it)["time"]));
    }
    LLSD oldest_first(LLSD::emptyArray());
    for (S32 i = messages.size() - 1; i >= 0; --i)
    {
        oldest_first.append(messages[i]);
    }
    response["messages"] = oldest_first;
}

void ALIMListener::getTranscript(const LLSD& request) const
{
    const LLIMModel::LLIMSession* session = LLIMModel::getInstance()->findIMSession(request["session_id"].asUUID());
    if (!session || session_info(session).isUndefined())
    {
        sendReply(llsd::map("error", stringize("no open session ", request["session_id"].asString())), request);
        return;
    }
    if (LLChatServiceHistory::historySuppressed())
    {
        sendReply(llsd::map("error", "chat history is unavailable"), request);
        return;
    }

    // The transcript is the ordinary log file plus its monthly shards. Group
    // logs used to be named without the " (group)" suffix; LLLogChat::
    // loadChatHistory falls back to those too.
    std::vector<std::string> paths;
    LLLogChat::getTranscriptFamily(session->mHistoryFileName, paths);
    const std::string& suffix = LLLogChat::getGroupChatSuffix();
    const std::string& name = session->mHistoryFileName;
    if (paths.empty() && session->isGroupSessionType() && name.size() > suffix.size() &&
        name.compare(name.size() - suffix.size(), suffix.size(), suffix) == 0)
    {
        LLLogChat::getTranscriptFamily(name.substr(0, name.size() - suffix.size()), paths);
    }

    const S32 count = llmax(request.has("count") ? request["count"].asInteger() : 1000, 0);
    const S32 skip = llmax(request.has("skip") ? request["skip"].asInteger() : 0, 0);

    LL::WorkQueue::ptr_t main = LL::WorkQueue::getInstance("mainloop");
    LL::WorkQueue::ptr_t general = LL::WorkQueue::getInstance("General");
    if (!main || !general)
    {
        sendReply(llsd::map("error", "no worker thread available"), request);
        return;
    }

    // Read on a worker, as the conversation preview does, and reply from the
    // main thread.
    const bool posted = main->postTo(general,
        [paths, count, skip]()
        {
            std::list<LLSD> messages;
            LLSD params;
            params["load_all_history"] = true;
            params["cut_off_todays_date"] = false;
            for (const std::string& path : paths)
            {
                LLLogChat::loadChatHistoryExact(path, messages, params);
            }

            const S32 total = static_cast<S32>(messages.size());
            const S32 end = llmax(total - skip, 0);
            const S32 begin = llmax(end - count, 0);
            auto page = std::make_shared<LLSD>(llsd::map("total", total, "more", begin > 0));
            LLSD& out = (*page)["messages"] = LLSD::emptyArray();
            S32 index = 0;
            for (const LLSD& message : messages)
            {
                if (index >= begin && index < end)
                {
                    out.append(llsd::map("from", message[LL_IM_FROM],
                                         "from_id", message[LL_IM_FROM_ID],
                                         "message", message[LL_IM_TEXT],
                                         "time", message[LL_IM_TIME],
                                         "datetime", message[LL_IM_DATE_TIME]));
                }
                ++index;
            }
            return page;
        },
        [request](std::shared_ptr<LLSD> page)
        {
            if (LLChatServiceHistory::historySuppressed())
            {
                sendReply(llsd::map("error", "chat history is unavailable"), request);
                return;
            }
            sendReply(*page, request);
        });
    if (!posted)
    {
        sendReply(llsd::map("error", "couldn't start reading the transcript"), request);
    }
}

void ALIMListener::sendMessage(const LLSD& request) const
{
    Response response(LLSD(), request);
    const LLUUID session_id = request["session_id"].asUUID();
    const LLIMModel::LLIMSession* session = LLIMModel::getInstance()->findIMSession(session_id);
    if (!session || session_info(session).isUndefined())
    {
        return response.error(stringize("no open session ", request["session_id"].asString()));
    }
    if (!session->mSessionInitialized)
    {
        return response.error("the session is still starting; try again shortly");
    }

    std::string text = request["message"].asString();
    LLStringUtil::trim(text);
    if (text.empty())
    {
        return response.error("empty message");
    }

    // As LLFloaterIMSession::sendMsg() does, minus its queueing for sessions
    // that are still starting.
    LLIMModel::sendMessage(utf8str_truncate(text, MAX_MSG_BUF_SIZE - 1),
                           session_id, session->mOtherParticipantID, session->mType);
}

void ALIMListener::getFriends(const LLSD& request) const
{
    Response response(LLSD(), request);
    LLAvatarTracker::buddy_map_t buddies;
    LLAvatarTracker::instance().copyBuddyList(buddies);
    LLSD friends(LLSD::emptyArray());
    for (const auto& [avatar_id, relationship] : buddies)
    {
        LLAvatarName av_name;
        const std::string name = LLAvatarNameCache::get(avatar_id, &av_name) ? av_name.getCompleteName() : std::string();
        friends.append(llsd::map("id", avatar_id,
                                 "name", name,
                                 "online", relationship && relationship->isOnline()));
    }
    response["friends"] = friends;
}

void ALIMListener::getAgent(const LLSD& request) const
{
    Response response(LLSD(), request);
    response["id"] = gAgentID;
    response["username"] = gAgentID.notNull() ? gAgentUsername : std::string();
    LLAvatarName av_name;
    response["display_name"] = (gAgentID.notNull() && LLAvatarNameCache::get(gAgentID, &av_name))
        ? av_name.getDisplayName() : std::string();
}

void ALIMListener::startIM(const LLSD& request) const
{
    Response response(LLSD(), request);
    const LLUUID avatar_id = request["avatar_id"].asUUID();
    if (avatar_id.isNull() || avatar_id == gAgentID)
    {
        return response.error(stringize("can't start an IM with ", request["avatar_id"].asString()));
    }
    LLAvatarActions::startIM(avatar_id);
    response["session_id"] = LLIMMgr::computeSessionID(IM_NOTHING_SPECIAL, avatar_id);
}

void ALIMListener::sessionAdded(const LLUUID& session_id, const std::string&, const LLUUID&, bool)
{
    LLSD info = session_info(session_id);
    if (info.isDefined())
    {
        post(llsd::map("type", "session_added", "session", info));
    }
}

void ALIMListener::sessionActivated(const LLUUID& session_id, const std::string&, const LLUUID&)
{
    LLSD info = session_info(session_id);
    if (info.isDefined())
    {
        post(llsd::map("type", "session_updated", "session", info));
    }
}

void ALIMListener::sessionRemoved(const LLUUID& session_id)
{
    post(llsd::map("type", "session_removed", "session_id", session_id));
}

void ALIMListener::sessionIDUpdated(const LLUUID& old_session_id, const LLUUID& new_session_id)
{
    post(llsd::map("type", "session_id_updated",
                   "old_session_id", old_session_id,
                   "new_session_id", new_session_id,
                   "session", session_info(new_session_id)));
}

void ALIMListener::onNewMessage(const LLSD& msg) const
{
    post(llsd::map("type", "message",
                   "session_id", msg["session_id"],
                   "from", msg["from"],
                   "from_id", msg["from_id"],
                   "message", msg["message"],
                   "time", msg["time"]));
}

void ALIMListener::post(const LLSD& event) const
{
    LLEventPumps::instance().obtain(EVENTS_PUMP).post(event);
}
