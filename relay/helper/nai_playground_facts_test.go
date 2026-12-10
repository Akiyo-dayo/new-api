package helper_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The image studio (web/src/features/image-studio) draws through the dashboard
// playground relay, /pg/images/generations, with the signed-in session. Its
// NovelAI requests put the size at the top level and steps / references in
// parameters. This pins that such a request, after PlaygroundContext has
// authenticated it and rewritten the path, is billed from the same facts as a
// /v1 request: the right size, steps, reference count and image count, for the
// session's own user and group.
func TestNAIFactsSurvivePlaygroundRelay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldDB := model.DB
	oldType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldPath, oldMaster, oldRedis := common.SQLitePath, common.IsMasterNode, common.RedisEnabled
	common.SQLitePath = t.TempDir() + "/studio.db"
	common.IsMasterNode = false
	common.RedisEnabled = false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.User{}))
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		model.DB = oldDB
		common.SetDatabaseTypes(oldType, oldLogType)
		common.SQLitePath = oldPath
		common.IsMasterNode = oldMaster
		common.RedisEnabled = oldRedis
	})
	require.NoError(t, db.Create(&model.User{Id: 702, Username: "studio", Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}).Error)

	cases := []struct {
		name  string
		body  string
		facts helper.NAIFactsForTest
		cost  float64
		tier  string
	}{
		{
			name:  "free size",
			body:  `{"model":"nai-diffusion-5-full","group":"default","prompt":"x","n":1,"size":"832x1216","response_format":"b64_json","parameters":{"steps":28,"scale":5,"sampler":"k_euler_ancestral","negative_prompt":"lowres"}}`,
			facts: helper.NAIFactsForTest{Width: 832, Height: 1216, Pixels: 1011712, Steps: 28, Free: true, Units: 20},
			cost:  50000,
			tier:  "free",
		},
		{
			name: "large, 40 steps, one reference, two images",
			body: `{"model":"nai-diffusion-5-full","group":"default","prompt":"x","n":2,"size":"1024x1536","response_format":"b64_json","parameters":{"steps":40,"scale":5,"sampler":"k_euler_ancestral","character_reference":[{"image":"data:image/png;base64,AAAA","description":"style","strength":1}]}}`,
			facts: helper.NAIFactsForTest{Width: 1024, Height: 1536, Pixels: 1572864, Steps: 40, Refs: 1, Units: 41,
				AnlasV4: 46, AnlasV5: 67},
			cost: 1400000,
			tier: "A140",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			engine := gin.New()
			engine.POST("/pg/images/generations", func(c *gin.Context) {
				c.Set("id", 702)
				c.Set("session_id", "studio-session")
				c.Set("auth_version", int64(1))
				c.Set("session_version", int64(1))
				c.Set("role", common.RoleCommonUser)
			}, middleware.PlaygroundContext(), func(c *gin.Context) {
				reached = true
				assert.Equal(t, "/v1/images/generations", c.Request.URL.Path)
				assert.Equal(t, 702, c.GetInt("id"))
				assert.Equal(t, "default", c.GetString("token_group"))

				request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesGenerations)
				require.NoError(t, err)
				assert.Equal(t, tc.facts, helper.ComputeNAIFactsForTest(c))
				cost, trace := helper.NAIPriceForTest(t, c, &relaycommon.RelayInfo{Request: request})
				assert.InDelta(t, tc.cost, cost, 0.001)
				assert.Equal(t, tc.tier, trace.MatchedTier)
				c.Status(http.StatusNoContent)
			})
			request := httptest.NewRequest(http.MethodPost, "/pg/images/generations", strings.NewReader(tc.body))
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, request)
			require.Equal(t, http.StatusNoContent, recorder.Code, recorder.Body.String())
			require.True(t, reached)
		})
	}
}
