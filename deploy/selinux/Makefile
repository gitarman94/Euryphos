POLICY_NAME := euryphos
POLICY_VERSION := 1.0.0
POLICY_FILE := $(POLICY_NAME).pp

.PHONY: all clean
all: $(POLICY_FILE)

$(POLICY_FILE): $(POLICY_NAME).te $(POLICY_NAME).fc
	$(MAKE) -f /usr/share/selinux/devel/Makefile $(POLICY_FILE)

clean:
	rm -rf tmp $(POLICY_FILE) *~
