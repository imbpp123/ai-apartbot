# Architecture

- ModelClient - client for LLM integration. Use OpenAI SDK for ChatGPT models integration.
- FilterService - application service that contains logic how to work with filter for ModelClient. It is tool for ModelClient.  
- ConversationRepository - in-memory storage for conversation between roles (user, agent)
- FilterRepository - in-memory storage for editable and active apartment filters
- PermissionGuard - check permissions for api client calls
- ToolOrchestration - orchestrate tools function calls and permissions
- run_program - function that implements the filter fill and activate flow

## Apartment filter

Fields:
- Rental period: long | short | any. Use the category stated in the apartment message.
- Rooms: min or/and max integer number or any
- Price: min or/and max monthly rent in whole euros or any
- Location: a set of administrative districts (Bezirk):
  Mitte, Friedrichshain-Kreuzberg, Pankow, Charlottenburg-Wilmersdorf,
  Spandau, Steglitz-Zehlendorf, Tempelhof-Schöneberg, Neukölln,
  Treptow-Köpenick, Marzahn-Hellersdorf, Lichtenberg, Reinickendorf.
  Any selected district can match. The value any means all of Berlin.
- Space: min or/and max integer square meters or any

All fields are optional. In Python, use None for both unset fields and any.
None adds no constraint for that field; for location, it means all of Berlin.
An empty filter allows all incoming messages.

Filter models are mutable. The in-memory FilterRepository makes deep copies on reads,
saves, and activation, including nested ranges and district sets. Editable and active
filters remain independent. Changes to a returned model require an explicit save.
Future database implementations must preserve this isolation.

## Apartment search flow

1. Create or edit an apartment filter. The previous active filter stays in use during editing.
2. Show all five fields of the edited filter, with their values and limits.
   Show unset fields as having no restriction. For an empty filter, state that all incoming messages will be received.
3. Ask for user permission to activate the shown filter, even if it is empty.
4. After permission, replace the active filter with the shown filter.
   If the edited filter changes, show it again and ask for permission again before activation.

## Apartment message example

[26.10.2026 11:42] Long term: 1 rooms for €720 flat offering at Lucy-Lameck-Str. 47, Neukölln (Ortsteil), Berlin. 
https://www.immobilienscout24.de/expose/172084369#/

## Rules

Each module should be in separate file or folder inside src/. Tests should be located in tests/ folder.
Place domain models in src/apartbot/domain/ and repositories in src/apartbot/repository/.
Place application services in src/apartbot/service/.

Store the model prompt in a separate text file so it can be edited without changing Python code.
