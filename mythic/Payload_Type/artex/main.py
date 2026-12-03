import mythic_container

# Importing the package registers the payload type (builder) and every
# command module in artex/agent_functions/.
import artex  # noqa: F401

mythic_container.mythic_service.start_and_run_forever()
